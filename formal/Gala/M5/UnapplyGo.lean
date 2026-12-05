/-
  # M5, step 4b2: GoCore's runs of a sealed case's `Unapply`

  The transformer declares, beside each case's `Apply` (`SealedGo.lean`), its `Unapply`:

  ```
  func (_ C) Unapply(v T) bool { return v._variant == _T_C }                     // no field
  func (_ C) Unapply(v T) std.Option[K] {                                        // one field F
      if v._variant == _T_C { return std.Some[K]{}.Apply(v.F.Get()) }
      return std.None[K]{}.Apply()
  }
  func (_ C) Unapply(v T) std.Option[std.Tuple[K1, K2]] {                        // two fields
      if v._variant == _T_C {
          return std.Some[std.Tuple[K1, K2]]{}.Apply(std.Tuple[K1, K2]{V1: std.NewImmutable(v.F1.Get()), V2: std.NewImmutable(v.F2.Get())})
      }
      return std.None[std.Tuple[K1, K2]]{}.Apply()
  }
  ```

  A `match` arm `case C(p1, ..)` calls `C{}.Unapply(subject)` (step 4c). This file runs that
  call in GoCore (`unapply_correct`): on a value of case `C'`, the result is `C' == C` for a
  case of no field, else `Some` of the case's field (or of the pair of its two fields) when
  `C' = C` and `None` otherwise, exactly what galaspec's `matchPat` branches on for the
  extractor `C(..)` (`c' != c`, then the fields), and it takes exactly `unapplyU` steps:
  `1` for a case of no field, `4` (`2` on a miss) for one field, `7` (`2` on a miss) for two.
  A case of three fields or more needs `std.Tuple3` and on, which the excerpt does not copy;
  the sealed table refuses it.
-/
import Gala.M5.Call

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
def someApplyMethod : Method :=
  { file := 1, recvName := "_", ptr := false, recvTParams := ["T"], sig := someApplySig, body := some someApplyBody }
def noneApplyMethod : Method :=
  { file := 1, recvName := "_", ptr := false, recvTParams := ["T"], sig := noneApplySig, body := some noneApplyBody }

/-- **The standard library of `cx` holds `stdExcerptS`'s `Option` and `Tuple`** as declared
    there: `Option`, its tag constants, `Some` and `None` with their `Apply` (file `1`), and
    `Tuple` (file `2`). -/
structure StdOptOK (cx : Ctx) (p : PkgCtx) : Prop extends StdOK cx p where
  opt : p.objs.get? "Option" = some (.type 1 optSpec)
  some_ : p.objs.get? "Some" = some (.type 1 (optCaseSpec "Some"))
  none_ : p.objs.get? "None" = some (.type 1 (optCaseSpec "None"))
  tup : p.objs.get? "Tuple" = some (.type 2 tupleSpec)
  kSome : p.objs.get? "_Option_Some" = some (.const 1 (some (.ident "uint8")) (some (.intLit 1)) 0)
  kNone : p.objs.get? "_Option_None" = some (.const 1 (some (.ident "uint8")) (some (.intLit 0)) 1)
  someA : p.methods.get? "Some.Apply" = some someApplyMethod
  noneA : p.methods.get? "None.Apply" = some noneApplyMethod
  u8 : p.objs.contains "uint8" = false

/-- `std.N[args]`, a type of the standard library. -/
def stdTy (N : String) (args : List Ty) : Ty := .named stdPath N args

/-- `std.Option[t]` -/
def optTy (t : Ty) : Ty := stdTy "Option" [t]

/-- A base kind's Go type. -/
def bTy (b : BKind) : Ty := kindTy b.kind

/-- The Go type of what `Unapply` puts in its `Some`. -/
def payloadTy (fl : List (String × BKind)) : Ty :=
  match fl with
  | [(_, b)] => bTy b
  | _ => stdTy "Tuple" (fl.map fun xb => bTy xb.2)

/-- `std.Option[t]`'s value: `Value` and the tag (`1` for `Some`, `0` for `None`). -/
def optV (t : Ty) (w : Val) (tag : Nat) : Val := .struct_ (optTy t) [.struct_ (immTy t) [w], .int (.int .uint8) tag]

/-- What `Unapply` puts in its `Some`, of galaspec's field values `vs`: the field's Go
    value, or the pair of them. -/
def payloadV (fl : List (String × BKind)) (vs : List Spec.Val) : Val :=
  match fl with
  | [_] => baseGo (vs.getD 0 .unit)
  | _ => .struct_ (payloadTy fl) ((fl.zipIdx.map fun (xb, i) => .struct_ (immTy (bTy xb.2)) [baseGo (vs.getD i .unit)]))

/-- The zero value of the payload's type. -/
def payloadZ (fl : List (String × BKind)) : Val :=
  match fl with
  | [(_, b)] => b.zero
  | _ => .struct_ (payloadTy fl) (fl.map fun xb => .struct_ (immTy (bTy xb.2)) [xb.2.zero])

/-- **What `C{}.Unapply` returns**, of `r`, galaspec's case test and fields (`some vs` when
    the value is of case `C`, with fields `vs`; `none` when not): `true` or `false` for a
    case of no field, else `Some` of the payload or `None` (`Option`'s zero, tag `0`). -/
def unapplyVal (fl : List (String × BKind)) (r : Option (List Spec.Val)) : Val :=
  if fl.isEmpty then .bool .bool r.isSome
  else match r with
    | some vs => optV (payloadTy fl) (payloadV fl vs) 1
    | none => optV (payloadTy fl) (payloadZ fl) 0

/-- **The steps `C{}.Unapply` takes**: its own; then on a hit `v.F.Get()` per field, the
    pair's `std.NewImmutable` per field when there are two, `Some.Apply` and its
    `NewImmutable`; on a miss `None.Apply`. -/
def unapplyU (fl : List (String × BKind)) (hit : Bool) : Nat :=
  if fl.isEmpty then 1
  else if hit then (if fl.length = 1 then 4 else 7) else 2

/-! ## `v._variant == _T_C` -/

/-- **`v._variant`**, `v` a local holding a value of a sealed `main.T` of tag `t'`: the tag,
    no step. -/
theorem evalExpr_variant {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) (n : Nat) (env : Env)
    (cell : Nat) (fl : List (String × BKind)) (vs : List Spec.Val) (t' : Nat)
    (hl : env.lookup "v" = some cell) (g : St)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs t'))) :
    (evalExpr cx (n + 13) env (.selector (.ident "v") "_variant")).run.run g =
      (.ok (.int (.int .uint8) t'), g) := by
  have hi := findIdx_nodup _ hnd _ _ _ (sealedTys_variant cs)
  have hf := field_sealed hs h (n + 2) (sealedWs cs fl vs t') "_variant" _ hi g
  have hw : (sealedWs cs fl vs t')[(slotsOf cs).length]? = some (.int (.int .uint8) t') := by
    simp [sealedWs]
  rw [hw] at hf
  rw [show n + 13 = (n + 12) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [show n + 12 = (n + 11) + 1 from rfl, selector.eq_def]
  simp only [hl, Option.isNone_some, Bool.false_eq_true, ite_false, grun_bind]
  rw [show n + 11 = (n + 10) + 1 from rfl,
    operand_local cx (n + 10) env "v" cell _ g hl hc (fun _ h => by cases h)]
  simp only []
  rw [show n + 10 = (n + 9) + 1 from rfl, selectOn.eq_def]
  simp only [grun_bind]
  rw [show n + 10 = n + 2 + 8 from rfl, hf]
  rfl

/-- `==` on two `uint8`s. -/
theorem binary_u8_eq (cx : Ctx) (n : Nat) (x y : Int) (g : St) :
    (binary cx (n + 3) "==" (.int (.int .uint8) x) (.int (.int .uint8) y)).run.run g =
      (.ok (.bool (.untyped .bool) (x == y)), g) := by
  simp [binary, Val.ty, Val.materializeTyped, equal, Val.dyn, Val.materialize, Ty.isUntyped]
  rfl

/-- **`v._variant == _T_C`**, `v` a local holding a value of tag `t'`, `_T_C` the constant
    `uint8(tag)`: whether the tags are equal, no step. -/
theorem evalExpr_isCase {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) (n : Nat) (env : Env)
    (C : String) (tag fiK i : Nat)
    (hK : pm.objs.get? (tagName T C) = some (.const fiK (some (.ident "uint8")) (some (.intLit tag)) i))
    (ht : tag < 256) (htn : tagName T C ≠ "_") (hp : env.pkg = "main") (hlK : env.lookup (tagName T C) = none)
    (hio : env.iota = none)
    (cell : Nat) (fl : List (String × BKind)) (vs : List Spec.Val) (t' : Nat)
    (hl : env.lookup "v" = some cell) (g : St)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs t'))) :
    (evalExpr cx (n + 14) env (isCaseE T C)).run.run g =
      (.ok (.bool (.untyped .bool) ((t' : Int) == tag)), g) := by
  unfold isCaseE
  rw [evalExpr_binary cx (n + 13) env "==" _ _ (by decide) (by decide) hio, grun_bind,
    evalExpr_variant hs h hnd n env cell fl vs t' hl g hc]
  simp only []
  rw [grun_bind, show n + 13 = (n + 7) + 6 from rfl, evalExpr_tag h (n + 7) env _ tag fiK i hK ht hp hlK htn]
  simp only []
  rw [show n + 7 + 6 = (n + 10) + 3 from rfl, binary_u8_eq]

/-! ## Types of the standard library, named in `main` -/

/-- **`std.N[te]`**, `N` a generic type of one parameter the standard library declares,
    `te` of type `t` where it is written: `std.N[t]`. -/
theorem evalType_std1 {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (N : String) (fiN : Nat) (te0 : Expr)
    (hN : p.objs.get? N = some (.type fiN (.mk N immTps false te0)))
    (n : Nat) (env : Env) (te : Expr) (t : Ty)
    (g : St) (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk : (evalType cx (n + 2) env te).run.run g = (.ok t, g)) :
    (evalType cx (n + 4) env (.index (stdSel N) [te])).run.run g = (.ok (stdTy N [t]), g) := by
  have h1 := h.pkg
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hN
  unfold evalType
  rw [show n + 3 = (n + 2) + 1 from rfl, typeOf?.eq_def]
  simp only [stdSel]
  simp [hq, himp, h1, hN, immTps, hk, stdTy]
  rfl

/-- **`std.N[te1, te2]`**, `N` a generic type of two parameters. -/
theorem evalType_std2 {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (N : String) (fiN : Nat) (tps : List Field)
    (te0 : Expr) (htps : tps ≠ [])
    (hN : p.objs.get? N = some (.type fiN (.mk N tps false te0)))
    (n : Nat) (env : Env) (te1 te2 : Expr) (t1 t2 : Ty)
    (g : St) (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk1 : (evalType cx (n + 2) env te1).run.run g = (.ok t1, g))
    (hk2 : (evalType cx (n + 2) env te2).run.run g = (.ok t2, g)) :
    (evalType cx (n + 4) env (.index (stdSel N) [te1, te2])).run.run g = (.ok (stdTy N [t1, t2]), g) := by
  have h1 := h.pkg
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hN
  obtain ⟨tp, tps', rfl⟩ : ∃ tp tps', tps = tp :: tps' := by
    cases tps with
    | nil => exact absurd rfl htps
    | cons a l => exact ⟨a, l, rfl⟩
  unfold evalType
  rw [show n + 3 = (n + 2) + 1 from rfl, typeOf?.eq_def]
  simp only [stdSel]
  simp [hq, himp, h1, hN, hk1, hk2, stdTy, List.mapM_cons, grun_bind]
  rfl

/-! ## Underlying types of `Option`, its cases and `Tuple` -/

theorem isLocal_false (N : String) (h : N.contains '·' = false) : isLocalTypeName N = false := by
  unfold isLocalTypeName localTypeSep; exact h

/-- A type parameter `x` bound to `t` in an environment of `std` with no locals. -/
theorem evalType_tp (cx : Ctx) (n : Nat) (env : Env) (x : String) (t : Ty) (g : St)
    (hl : env.lookup x = none) (ht : env.tenv.lookup x = some t) :
    (evalType cx (n + 2) env (.ident x)).run.run g = (.ok t, g) := by
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [hl, ht]
  rfl

/-- `Immutable[x]` in `std`, `x` a type parameter bound to `t`. -/
theorem evalType_immX {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (x : String) (t : Ty) (g : St)
    (hpk : env.pkg = stdPath) (hl : env.lookup x = none) (hli : env.lookup "Immutable" = none)
    (ht : env.tenv.lookup x = some t) :
    (evalType cx (n + 4) env (immE (.ident x))).run.run g = (.ok (immTy t), g) := by
  have h1 := h.pkg; have h2 := h.imm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hown : nameOwner cx env "Immutable" = some stdPath := by
    unfold nameOwner
    rw [hpk]
    simp [h1, Std.HashMap.contains_eq_isSome_getElem?, h2]
  simp only [immE]
  unfold evalType
  simp only [grun_bind]
  rw [show n + 3 = (n + 2) + 1 from rfl, typeOf?.eq_def]
  simp only
  simp [hli, hown, h1, h2, immSpec, immTps, evalType_tp cx n env x t _ hl ht]
  rfl

/-- `uint8`, named in `std`, which declares no `uint8`. -/
theorem evalType_u8std {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (g : St)
    (hpk : env.pkg = stdPath) (hl : env.lookup "uint8" = none) (ht : env.tenv.lookup "uint8" = none) :
    (evalType cx (n + 2) env (.ident "uint8")).run.run g = (.ok (.int .uint8), g) := by
  have h1 := h.pkg; have hu := h.u8
  simp only [Std.HashMap.get?_eq_getElem?] at h1
  have hex : exported "uint8" = false := by decide
  have ho : nameOwner cx env "uint8" = none := by
    unfold nameOwner; rw [hpk]
    simp [h1, hu, hex]
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [hl, ht, ho, universeType?, IntKind.ofName?]
  rfl

/-- `std`'s environment in file `fi` with type parameters `tenv`. -/
def stdEnv (fi : Nat) (tenv : List (String × Ty)) : Env := { pkg := stdPath, file := fi, tenv }

/-- **`std.Some[t]` and `std.None[t]`'s underlying type**: the struct of no field. -/
theorem underlying_optCase {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (N : String) (hloc : isLocalTypeName N = false)
    (hN : p.objs.get? N = some (.type 1 (optCaseSpec N))) (n : Nat) (t : Ty) (g : St) :
    (underlying cx (n + 3) (stdTy N [t])).run.run g = (.ok (.struct_ []), g) := by
  have h1 := h.pkg
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hN
  have hc : cx.pkgs.contains stdPath = true := by
    simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  simp only [stdTy]
  rw [underlying.eq_2]
  simp [hloc, hc, pkgCtx, h1, hN, optCaseSpec, bindTParams, immTps, fieldListNames]
  rw [show n + 2 = (n + 1) + 1 from rfl, evalType.eq_2]
  simp [fieldTypes, fieldNames]
  rw [underlying.eq_def]
  rfl

/-- `Option`'s fields' types. -/
def optFieldTys (t : Ty) : List (String × Ty) := [("Value", immTy t), ("_variant", .int .uint8)]

/-- **`std.Option[t]`'s underlying type**: `struct { Value Immutable[t]; _variant uint8 }`. -/
theorem underlying_opt {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (g : St) :
    (underlying cx (n + 7) (optTy t)).run.run g = (.ok (.struct_ (optFieldTys t)), g) := by
  have h1 := h.pkg; have hN := h.opt
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hN
  have hc : cx.pkgs.contains stdPath = true := by
    simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  have hloc : isLocalTypeName "Option" = false := isLocal_false _ (by simp [String.contains])
  simp only [optTy, stdTy]
  rw [underlying.eq_2]
  simp [hloc, hc, pkgCtx, h1, hN, optSpec, bindTParams, immTps, fieldListNames]
  rw [show n + 6 = (n + 5) + 1 from rfl, evalType.eq_2]
  have hI := evalType_immX h.toStdOK (n + 1) (stdEnv 1 [("T", t)]) "T" t g rfl (by simp [stdEnv, Env.lookup])
    (by simp [stdEnv, Env.lookup]) (by simp [stdEnv])
  have hU := evalType_u8std h (n + 3) (stdEnv 1 [("T", t)]) g rfl (by simp [stdEnv, Env.lookup]) (by simp [stdEnv])
  simp only [stdEnv] at hI hU
  simp [fieldTypes, fieldNames, grun_bind, List.mapM_cons, hI, hU]
  rw [underlying.eq_def]
  rfl

/-- `Tuple`'s fields' types. -/
def tupFieldTys (a b : Ty) : List (String × Ty) := [("V1", immTy a), ("V2", immTy b)]

/-- **`std.Tuple[a, b]`'s underlying type**: `struct { V1 Immutable[a]; V2 Immutable[b] }`. -/
theorem underlying_tuple {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (a b : Ty) (g : St) :
    (underlying cx (n + 7) (stdTy "Tuple" [a, b])).run.run g = (.ok (.struct_ (tupFieldTys a b)), g) := by
  have h1 := h.pkg; have hN := h.tup
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hN
  have hc : cx.pkgs.contains stdPath = true := by
    simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  have hloc : isLocalTypeName "Tuple" = false := isLocal_false _ (by simp [String.contains])
  simp only [stdTy]
  rw [underlying.eq_2]
  simp [hloc, hc, pkgCtx, h1, hN, tupleSpec, bindTParams, fieldListNames]
  rw [show n + 6 = (n + 5) + 1 from rfl, evalType.eq_2]
  have hA := evalType_immX h.toStdOK (n + 1) (stdEnv 2 [("A", a), ("B", b)]) "A" a g rfl
    (by simp [stdEnv, Env.lookup]) (by simp [stdEnv, Env.lookup]) (by simp [stdEnv])
  have hB := evalType_immX h.toStdOK (n + 1) (stdEnv 2 [("A", a), ("B", b)]) "B" b g rfl
    (by simp [stdEnv, Env.lookup]) (by simp [stdEnv, Env.lookup]) (by simp [stdEnv, List.lookup])
  simp only [stdEnv] at hA hB
  simp [fieldTypes, fieldNames, grun_bind, List.mapM_cons, hA, hB]
  rw [underlying.eq_def]
  rfl

/-! ## Zero values -/

/-- `Immutable[K]{value: zero}`, `K` a base kind's type. -/
theorem zero_immB {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (n : Nat) (b : BKind) (g : St) :
    (zero cx (n + 6) (immTy (bTy b))).run.run g = (.ok (.struct_ (immTy (bTy b)) [b.zero]), g) := by
  have := zero_fieldTy hs n false b.kind (fun g => zero_base cx (n + 3) _ (by cases b <;> rfl) g)
    (fun g => zero_base cx (n + 4) _ (by cases b <;> rfl) g) g
  simpa [fieldTy, zeroF, zeroOf_bkind, bTy] using this

/-- The payload of one or two fields. -/
def PayloadOK (fl : List (String × BKind)) : Prop := fl.length = 1 ∨ fl.length = 2

/-- **The zero value of the payload's type.** -/
theorem zero_payload {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (fl : List (String × BKind))
    (hfl : PayloadOK fl) (g : St) :
    (zero cx (n + 8) (payloadTy fl)).run.run g = (.ok (payloadZ fl), g) := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    have := zero_base cx (n + 6) b.kind (by cases b <;> rfl) g
    simpa [payloadTy, payloadZ, zeroOf_bkind, bTy] using this
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    simp only [payloadTy, payloadZ, List.map_cons, List.map_nil]
    rw [zero.eq_2]
    simp only [grun_bind, underlying_tuple h n (bTy b1) (bTy b2) g]
    simp only [tupFieldTys, List.mapM_cons, List.mapM_nil, grun_bind]
    rw [show n + 7 = (n + 1) + 6 from rfl, zero_immB h.toStdOK (n + 1) b1 g]
    simp only []
    rw [zero_immB h.toStdOK (n + 1) b2 g]
    rfl

/-- **`std.Option[t]`'s zero value**: `None`, its `Value` zero. -/
theorem zero_opt {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (z : Val)
    (hz : ∀ g, (zero cx (n + 7) t).run.run g = (.ok z, g)) (g : St) :
    (zero cx (n + 9) (optTy t)).run.run g = (.ok (optV t z 0), g) := by
  rw [zero.eq_2]
  simp only [grun_bind, show n + 8 = (n + 1) + 7 from rfl, underlying_opt h (n + 1) t g]
  simp only [optFieldTys, List.mapM_cons, List.mapM_nil, grun_bind]
  rw [zero.eq_2]
  simp only [grun_bind, show n + 7 = n + 3 + 4 from rfl, underlying_imm h.toStdOK (n + 3) t g]
  simp only [List.mapM_cons, List.mapM_nil, grun_bind]
  rw [show n + 3 + 4 = n + 7 from rfl, hz]
  simp only []
  simp only [show n + 1 + 7 = (n + 6) + 2 from rfl, zero_uint8 cx (n + 6)]
  rfl

/-! ## `NewImmutable(x)` inside `std` -/

/-- A typed value of type `t` that `NewImmutable` stores as it is. -/
structure Plain (w : Val) (t : Ty) : Prop where
  ty : w.ty = t
  typed : w.ty.isUntyped = false
  mat : w.materializeTyped = w
  np : ∀ what, w ≠ .poison what
  res : w.results = [w]

/-- **`NewImmutable(w)` called, `w` a plain value of type `t`**: one step, a new cell, the
    result `Immutable[t]{value: w}`. -/
theorem callValue_newImm_plain {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (ft t : Ty) (w z : Val)
    (hw : Plain w t) (hz : ∀ g', (zero cx (n + 4) t).run.run g' = (.ok z, g')) (g : St) (j : Nat)
    (hj : g.steps = j + 1) :
    (callValue cx (n + 11) (newImmFn ft) [w] false).run.run g =
      (.ok [.struct_ (immTy t) [w]], { g with steps := j, cells := g.cells.push w, types := g.types.push t }) := by
  have hinf := inferTArgs_newImm_typed (typeDefs cx stdDEnv) (noCoreType cx stdDEnv) w hw.typed g
  rw [hw.ty] at hinf
  rw [callValue_newImm h n ft t w g hinf]
  refine callBody_newImm h n t w w z g j hj (fun g' => ?_) hw.ty hw.mat hw.np hz
  have := convert_same cx (n + 8) w g' hw.mat
  rw [hw.ty] at this
  exact this

/-- **`NewImmutable(x)` in `std`'s code**, `x` a local holding a plain `w` of type `t`. -/
theorem evalExpr_newImmStd {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (x : String)
    (hpk : env.pkg = stdPath) (hl : env.lookup "NewImmutable" = none) (ht : env.tenv.lookup "NewImmutable" = none)
    (cell : Nat) (w z : Val) (t : Ty) (hw : Plain w t) (hz : ∀ g', (zero cx (n + 5) t).run.run g' = (.ok z, g'))
    (hx : env.lookup x = some cell) (hxn : x ≠ "_") (g : St) (hc : g.cells[cell]? = some w) (j : Nat)
    (hj : g.steps = j + 1) :
    (evalExpr cx (n + 14) env (.call (.ident "NewImmutable") [.ident x] false)).run.run g =
      (.ok (.struct_ (immTy t) [w]), { g with steps := j, cells := g.cells.push w, types := g.types.push t }) := by
  have h1 := h.pkg; have h2 := h.newImm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hown : nameOwner cx env "NewImmutable" = some stdPath := by
    unfold nameOwner; rw [hpk]
    simp [h1, Std.HashMap.contains_eq_isSome_getElem?, h2]
  have hty : (typeOf? cx (n + 12) env (.ident "NewImmutable")).run.run g = (.ok none, g) := by
    rw [typeOf?.eq_2]
    simp [hl, ht, hown, h1, h2]
    rfl
  have hdf : (declaredFunc? cx (n + 12) env (.ident "NewImmutable")).run.run g =
      (.ok (some (newImmFn (.func_ [] [] false))), g) := by
    unfold declaredFunc?
    simp [hl, hown, h1, h2, newImmFn]
    rfl
  have hgen : genericArgsNeeded cx env (newImmFn (.func_ [] [] false)) [.ident x] false = false := by
    simp [genericArgsNeeded, newImmFn, h1, h2, genericRef?, hx]
  have hargs : (evalArgs cx (n + 12) env [.ident x]).run.run g = (.ok [w], g) := by
    rw [evalArgs.eq_2]
    simp only [grun_bind, evalExpr_local cx (n + 10) env x cell w g hx hc hw.np hxn, hw.res]
    rfl
  rw [show n + 14 = (n + 13) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [grun_bind, evalCall.eq_2]
  simp only [grun_bind, hty]
  have hb : ((env.lookup "NewImmutable").isNone && (nameOwner cx env "NewImmutable").isNone) = false := by
    simp [hown]
  simp only [hb, Bool.false_eq_true, ite_false]
  rw [grun_bind, hdf]
  simp only [hgen, Bool.false_eq_true, ite_false]
  rw [grun_bind, hargs]
  simp only []
  have hcv := callValue_newImm_plain h (n + 1) (.func_ [] [] false) t w z hw hz g j hj
  rw [show n + 1 + 11 = n + 12 from rfl] at hcv
  rw [hcv]
  rfl

/-! ## `Some.Apply` and `None.Apply` -/

/-- **`_Option_Some` or `_Option_None` read in `std`'s code** (no local of its name): the
    `uint8` constant `1` or `0`, no step. -/
theorem evalExpr_optTag {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (x : String) (tag i : Nat)
    (hc : p.objs.get? x = some (.const 1 (some (.ident "uint8")) (some (.intLit tag)) i)) (ht : tag < 256)
    (hpk : env.pkg = stdPath) (hl : env.lookup x = none) (hx : x ≠ "_") (g : St) :
    (evalExpr cx (n + 6) env (.ident x)).run.run g = (.ok (.int (.int .uint8) tag), g) := by
  have hpm := h.pkg
  simp only [Std.HashMap.get?_eq_getElem?] at hpm hc
  have ho : nameOwner cx env x = some stdPath := by
    unfold nameOwner; rw [hpk]
    simp [hpm, Std.HashMap.contains_eq_isSome_getElem?, hc]
  have hu := evalType_u8std h (n + 2) { pkg := stdPath, file := 1 } g rfl (by simp [Env.lookup]) (by simp)
  simp [evalExpr, hl, ho]
  rw [show n + 5 = (n + 4) + 1 from rfl, evalName.eq_def]
  simp [pkgCtx, hpm, hc, grun_bind, evalExpr_intLit]
  rw [hu]
  simp only []
  rw [show n + 4 = (n + 3) + 1 from rfl, conversion.eq_def]
  simp only [grun_bind]
  have hun : (underlying cx (n + 3) (.int .uint8)).run.run g = (.ok (.int .uint8), g) := by
    unfold underlying; rfl
  rw [hun]
  simp [uint8_represents tag ht]
  rfl

/-- **`Option[T]`** in `std`'s code, `T` bound to `t`: `std.Option[t]`. -/
theorem evalType_optE {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (t : Ty) (g : St)
    (hpk : env.pkg = stdPath) (hlT : env.lookup "T" = none) (hlO : env.lookup "Option" = none)
    (ht : env.tenv.lookup "T" = some t) :
    (evalType cx (n + 4) env (optE (.ident "T"))).run.run g = (.ok (optTy t), g) := by
  have h1 := h.pkg; have h2 := h.opt
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hown : nameOwner cx env "Option" = some stdPath := by
    unfold nameOwner; rw [hpk]
    simp [h1, Std.HashMap.contains_eq_isSome_getElem?, h2]
  simp only [optE]
  unfold evalType
  simp only [grun_bind]
  rw [show n + 3 = (n + 2) + 1 from rfl, typeOf?.eq_def]
  simp only
  simp [hlO, hown, h1, h2, optSpec, immTps, evalType_tp cx n env "T" t _ hlT ht, optTy, stdTy]
  rfl

/-- The zero value of `t` is `z`, at every fuel from `8` on. -/
def ZeroAt (cx : Ctx) (t : Ty) (z : Val) : Prop := ∀ m g, (zero cx (m + 8) t).run.run g = (.ok z, g)

/-- `Immutable[t]`'s zero value. -/
theorem zero_immAt {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) {t : Ty} {z : Val} (hz : ZeroAt cx t z) (m : Nat) (g : St) :
    (zero cx (m + 10) (immTy t)).run.run g = (.ok (.struct_ (immTy t) [z]), g) := by
  rw [zero.eq_2]
  simp only [grun_bind, show m + 9 = (m + 5) + 4 from rfl, underlying_imm hs (m + 5) t g]
  simp only [List.mapM_cons, List.mapM_nil, grun_bind]
  rw [show m + 5 + 4 = (m + 1) + 8 from rfl, hz (m + 1) g]
  rfl

/-- **`Some.Apply`'s literal** `Option[T]{Value: NewImmutable(Value), _variant: _Option_Some}`,
    `Value` a local holding a plain `w` of type `t`: `Some(w)`, `NewImmutable`'s step and cell. -/
theorem evalExpr_someLit {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (t : Ty)
    (hpk : env.pkg = stdPath) (hlT : env.lookup "T" = none) (hlO : env.lookup "Option" = none)
    (hlN : env.lookup "NewImmutable" = none) (hlK : env.lookup "_Option_Some" = none)
    (htenv : env.tenv = [("T", t)])
    (cell : Nat) (w z : Val) (hw : Plain w t) (hz : ZeroAt cx t z)
    (hx : env.lookup "Value" = some cell) (g : St) (hc : g.cells[cell]? = some w) (j : Nat)
    (hj : g.steps = j + 1) :
    (evalExpr cx (n + 20) env (.composite (some (optE (.ident "T")))
        [.keyValue (.ident "Value") (.call (.ident "NewImmutable") [.ident "Value"] false),
         .keyValue (.ident "_variant") (.ident "_Option_Some")])).run.run g =
      (.ok (optV t w 1), { g with steps := j, cells := g.cells.push w, types := g.types.push t }) := by
  have he := evalType_optE h (n + 15) env t g hpk hlT hlO (by rw [htenv]; rfl)
  simp only [optE] at he ⊢
  rw [evalExpr.eq_def]
  simp only
  rw [grun_bind, show n + 19 = (n + 15) + 4 from rfl, he]
  simp only []
  rw [show n + 15 + 4 = (n + 18) + 1 from rfl, composite.eq_def]
  simp only [grun_bind, show n + 18 = (n + 11) + 7 from rfl, underlying_opt h (n + 11) t g]
  simp only [optFieldTys, List.mapM_cons, List.mapM_nil, grun_bind]
  rw [show n + 11 + 7 = (n + 8) + 10 from rfl, zero_immAt h.toStdOK hz (n + 8) g]
  simp only []
  rw [show n + 8 + 10 = (n + 16) + 2 from rfl, zero_uint8 cx (n + 16) g]
  simp only [List.forIn_cons, List.forIn_nil]
  have hf1 : List.findIdx? (fun x => x.fst == "Value") [("Value", immTy t), ("_variant", Ty.int IntKind.uint8)] = some 0 := by
    simp [List.findIdx?, List.findIdx?.go]
  have hf2 : List.findIdx? (fun x => x.fst == "_variant") [("Value", immTy t), ("_variant", Ty.int IntKind.uint8)] = some 1 := by
    simp [List.findIdx?, List.findIdx?.go]
  have hN := evalExpr_newImmStd h.toStdOK (n + 4) env "Value" hpk hlN (by rw [htenv]; rfl) cell w z t hw
    (fun g' => by rw [show n + 4 + 5 = (n + 1) + 8 from rfl]; exact hz (n + 1) g') hx (by decide) g hc j hj
  have hK := evalExpr_optTag h (n + 12) env "_Option_Some" 1 0 h.kSome (by decide) hpk hlK (by decide)
    { g with steps := j, cells := g.cells.push w, types := g.types.push t }
  simp only [hf1, hf2, grun_bind, run_pureM]
  rw [show n + 16 + 2 = n + 4 + 14 from rfl, hN]
  simp only []
  have hc1 := convert_same cx (n + 17) (.struct_ (immTy t) [w]) { g with steps := j, cells := g.cells.push w, types := g.types.push t } rfl
  simp only [Val.ty] at hc1
  have hg0 : ([("Value", immTy t), ("_variant", Ty.int IntKind.uint8)][0]!).snd = immTy t := rfl
  have hg1 : ([("Value", immTy t), ("_variant", Ty.int IntKind.uint8)][1]!).snd = .int .uint8 := rfl
  rw [hg0, show n + 4 + 14 = (n + 17) + 1 from rfl, hc1]
  simp only [run_pureM, grun_bind]
  rw [show n + 17 + 1 = n + 12 + 6 from rfl, hK]
  simp only []
  rw [hg1]
  have hc2 := convert_same cx (n + 17) (.int (.int .uint8) ((1 : Nat) : Int)) { g with steps := j, cells := g.cells.push w, types := g.types.push t } rfl
  simp only [Val.ty] at hc2
  rw [show n + 12 + 6 = (n + 17) + 1 from rfl]
  rw [hc2]
  rfl


/-- **`None.Apply`'s literal** `Option[T]{_variant: _Option_None}`: `None`, no step. -/
theorem evalExpr_noneLit {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (t : Ty)
    (hpk : env.pkg = stdPath) (hlT : env.lookup "T" = none) (hlO : env.lookup "Option" = none)
    (hlK : env.lookup "_Option_None" = none) (htenv : env.tenv = [("T", t)])
    (z : Val) (hz : ZeroAt cx t z) (g : St) :
    (evalExpr cx (n + 20) env (.composite (some (optE (.ident "T")))
        [.keyValue (.ident "_variant") (.ident "_Option_None")])).run.run g = (.ok (optV t z 0), g) := by
  have he := evalType_optE h (n + 15) env t g hpk hlT hlO (by rw [htenv]; rfl)
  simp only [optE] at he ⊢
  rw [evalExpr.eq_def]
  simp only
  rw [grun_bind, show n + 19 = (n + 15) + 4 from rfl, he]
  simp only []
  rw [show n + 15 + 4 = (n + 18) + 1 from rfl, composite.eq_def]
  simp only [grun_bind, show n + 18 = (n + 11) + 7 from rfl, underlying_opt h (n + 11) t g]
  simp only [optFieldTys, List.mapM_cons, List.mapM_nil, grun_bind]
  rw [show n + 11 + 7 = (n + 8) + 10 from rfl, zero_immAt h.toStdOK hz (n + 8) g]
  simp only []
  rw [show n + 8 + 10 = (n + 16) + 2 from rfl, zero_uint8 cx (n + 16) g]
  simp only [List.forIn_cons, List.forIn_nil]
  have hf2 : List.findIdx? (fun x => x.fst == "_variant") [("Value", immTy t), ("_variant", Ty.int IntKind.uint8)] = some 1 := by
    simp [List.findIdx?, List.findIdx?.go]
  have hK := evalExpr_optTag h (n + 12) env "_Option_None" 0 1 h.kNone (by decide) hpk hlK (by decide) g
  simp only [hf2, grun_bind, run_pureM]
  rw [show n + 16 + 2 = n + 12 + 6 from rfl, hK]
  simp only []
  have hg1 : ([("Value", immTy t), ("_variant", Ty.int IntKind.uint8)][1]!).snd = .int .uint8 := rfl
  rw [hg1]
  have hc2 := convert_same cx (n + 17) (.int (.int .uint8) ((0 : Nat) : Int)) g rfl
  simp only [Val.ty] at hc2
  rw [show n + 12 + 6 = (n + 17) + 1 from rfl, hc2]
  rfl


/-- The environment `Some.Apply` and `None.Apply` run in, `T` bound to `t`. -/
def optEnv (t : Ty) : Env := { pkg := stdPath, file := 1, tenv := [("T", t)], targs := [t] }

/-- **`Some.Apply(w)` called** on receiver `r`, `w` plain of type `t`: two steps (its own
    and `NewImmutable`'s), three cells (the receiver, the parameter, `NewImmutable`'s),
    `Some(w)`. -/
theorem callBody_someApply {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (r w z : Val)
    (hw : Plain w t) (hz : ZeroAt cx t z) (g : St) (j : Nat) (hj : g.steps = j + 2) :
    (callBody cx (n + 26) (optEnv t) someApplySig (some someApplyBody) (some ("_", r)) [w] false).run.run g =
      (.ok [optV t w 1],
        { g with steps := j, cells := ((g.cells.push r).push w).push w, types := ((g.types.push r.ty).push t).push t }) := by
  have hT : ∀ g', (evalType cx (n + 25) (optEnv t) (.ident "T")).run.run g' = (.ok t, g') :=
    fun g' => evalType_tp cx (n + 23) (optEnv t) "T" t g' (by simp [optEnv, Env.lookup]) (by simp [optEnv])
  have hO : ∀ g', (evalType cx (n + 25) (optEnv t) (optE (.ident "T"))).run.run g' = (.ok (optTy t), g') :=
    fun g' => evalType_optE h (n + 21) (optEnv t) t g' rfl (by simp [optEnv, Env.lookup])
      (by simp [optEnv, Env.lookup]) (by simp [optEnv])
  have hcv : ∀ g', (convert cx (n + 25) t w).run.run g' = (.ok w, g') := fun g' => by
    have := convert_same cx (n + 24) w g' hw.mat
    rw [hw.ty] at this
    exact this
  rw [show n + 26 = (n + 25).succ from rfl, someApplySig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g (j + 1) hj, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [alloc, allocAs_run]
  have hbind : ∀ (e : Env) (cl : Nat), e.bind "_" cl = e := fun e cl => by simp [Env.bind]
  simp only [hbind]
  simp only [List.flatMap_cons, List.isEmpty_cons, List.isEmpty_nil, Bool.false_eq_true, ite_false, ite_true,
    List.map_cons, List.map_nil, List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil,
    bne_self_eq_false, List.zip_cons_cons, List.zip_nil_right, List.forIn_cons, List.forIn_nil,
    grun_bind, hT, hO, hcv, allocAs_run, List.mapM_cons, List.mapM_nil, run_pureM, emptyStr_isEmpty,
    Bool.not_true, gtryCatch, gget_run, gmodify_run]
  have hv : ("Value" : String) ≠ "_" := by decide
  let E : Env := (optEnv t).push.bind "Value" (g.cells.push r).size
  have hlk : ∀ y, y ≠ "Value" → E.lookup y = none := fun y hy => by
    simp only [E]
    rw [Env.lookup_bind _ _ _ _ hv, Env.lookup_push]
    simp [hy, optEnv, Env.lookup]
  have hpkE : E.pkg = stdPath := (env_bind_parts _ _ _).1
  have htE : E.tenv = [("T", t)] := (env_bind_parts _ _ _).2
  let G1 : St := { g with cells := (g.cells.push r).push w, types := (g.types.push r.ty).push t, steps := j + 1, defers := [] :: g.defers }
  let G2 : St := { g with cells := ((g.cells.push r).push w).push w, types := ((g.types.push r.ty).push t).push t, steps := j, defers := [] :: g.defers }
  have hb : (execStmts cx (n + 25) E someApplyBody).run.run G1 = (.error (.ret [optV t w 1]), G2) := by
    unfold someApplyBody
    rw [show n + 25 = (n + 21) + 4 from rfl, execStmts_ret1 cx (n + 21) E _ _]
    rw [show n + 21 + 1 = (n + 2) + 20 from rfl,
      evalExpr_someLit h (n + 2) E t hpkE (hlk _ (by decide)) (hlk _ (by decide)) (hlk _ (by decide))
        (hlk _ (by decide)) htE (g.cells.push r).size w z hw hz (by simp [E, Env.lookup_bind _ _ _ _ hv])
        _ (by simp [G1, Array.getElem_push]) j rfl]
    rfl
  simp only [E] at hb
  rw [hb]
  have hcs : ∀ g', (convert cx (n + 25) (optTy t) (optV t w 1)).run.run g' = (.ok (optV t w 1), g') :=
    fun g' => convert_same cx (n + 24) (optV t w 1) g' rfl
  simp [hcs, gget_run, grun_bind, id_pure]
  rfl


/-- **`None.Apply()` called** on receiver `r`: one step, the receiver's cell, `None`. -/
theorem callBody_noneApply {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (r z : Val)
    (hz : ZeroAt cx t z) (g : St) (j : Nat) (hj : g.steps = j + 1) :
    (callBody cx (n + 26) (optEnv t) noneApplySig (some noneApplyBody) (some ("_", r)) [] false).run.run g =
      (.ok [optV t z 0], { g with steps := j, cells := g.cells.push r, types := g.types.push r.ty }) := by
  have hO : ∀ g', (evalType cx (n + 25) (optEnv t) (optE (.ident "T"))).run.run g' = (.ok (optTy t), g') :=
    fun g' => evalType_optE h (n + 21) (optEnv t) t g' rfl (by simp [optEnv, Env.lookup])
      (by simp [optEnv, Env.lookup]) (by simp [optEnv])
  rw [show n + 26 = (n + 25).succ from rfl, noneApplySig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g j hj, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [alloc, allocAs_run]
  have hbind : ∀ (e : Env) (cl : Nat), e.bind "_" cl = e := fun e cl => by simp [Env.bind]
  simp only [hbind]
  simp only [List.flatMap_cons, List.isEmpty_cons, List.isEmpty_nil, Bool.false_eq_true, ite_false, ite_true,
    List.map_cons, List.map_nil, List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil,
    bne_self_eq_false, List.zip_cons_cons, List.zip_nil_right, List.zip_nil_left, List.forIn_cons, List.forIn_nil,
    grun_bind, hO, allocAs_run, List.mapM_cons, List.mapM_nil, run_pureM, emptyStr_isEmpty,
    Bool.not_true, gtryCatch, gget_run, gmodify_run]
  let E : Env := (optEnv t).push
  have hlk : ∀ y, E.lookup y = none := fun y => by
    simp only [E]
    rw [Env.lookup_push]
    simp [optEnv, Env.lookup]
  let G1 : St := { g with cells := g.cells.push r, types := g.types.push r.ty, steps := j, defers := [] :: g.defers }
  have hb : (execStmts cx (n + 25) E noneApplyBody).run.run G1 = (.error (.ret [optV t z 0]), G1) := by
    unfold noneApplyBody
    rw [show n + 25 = (n + 21) + 4 from rfl, execStmts_ret1 cx (n + 21) E _ _]
    rw [show n + 21 + 1 = (n + 2) + 20 from rfl,
      evalExpr_noneLit h (n + 2) E t rfl (hlk _) (hlk _) (hlk _) rfl z hz G1]
    rfl
  simp only [E] at hb
  rw [hb]
  have hcs : ∀ g', (convert cx (n + 25) (optTy t) (optV t z 0)).run.run g' = (.ok (optV t z 0), g') :=
    fun g' => convert_same cx (n + 24) (optV t z 0) g' rfl
  simp [hcs, gget_run, grun_bind, id_pure]
  rfl


/-! ## `std.Some[P]{}.Apply(..)` and `std.None[P]{}.Apply()` in `main` -/

/-- A case of `Option`, its `Apply` and that method's Go type at `t`. -/
structure OptCase (cx : Ctx) (p : PkgCtx) (N : String) (me : Method) : Prop where
  ty : p.objs.get? N = some (.type 1 (optCaseSpec N))
  meth : p.methods.get? (N ++ ".Apply") = some me
  loc : isLocalTypeName N = false
  file : me.file = 1
  recv : me.recvTParams = ["T"] ∧ me.ptr = false ∧ me.recvName = "_"

theorem optCase_some {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) : OptCase cx p "Some" someApplyMethod :=
  ⟨h.some_, h.someA, isLocal_false _ (by simp [String.contains]), rfl, rfl, rfl, rfl⟩

theorem optCase_none {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) : OptCase cx p "None" noneApplyMethod :=
  ⟨h.none_, h.noneA, isLocal_false _ (by simp [String.contains]), rfl, rfl, rfl, rfl⟩

/-- **`std.N[te]{}`**, `N` a case of `Option` and `te` of type `t`: its value, no step. -/
theorem evalExpr_optCaseLit {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {N : String} {me : Method}
    (hN : OptCase cx p N me) (n : Nat) (env : Env) (te : Expr) (t : Ty) (g : St)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk : (evalType cx (n + 2) env te).run.run g = (.ok t, g)) :
    (evalExpr cx (n + 5) env (.composite (some (.index (stdSel N) [te])) [])).run.run g =
      (.ok (.struct_ (stdTy N [t]) []), g) := by
  have he := evalType_std1 h.toStdOK N 1 _ hN.ty n env te t g hq himp hk
  rw [evalExpr.eq_def]
  simp only
  rw [grun_bind, he]
  simp only []
  rw [show n + 4 = (n + 3) + 1 from rfl, composite.eq_def]
  simp only [grun_bind, underlying_optCase h.toStdOK N hN.loc hN.ty n t g]
  rfl


/-- The method value `std.N[t]{}.Apply`, its receiver in cell `cell`. -/
def optApplyFn (N : String) (t ft : Ty) (cell : Nat) : Val := .func_ ft (some (.method stdPath N "Apply" [t] cell))

/-- **`std.N[t]{}.Apply`, the method value**: the receiver saved in a new cell, the method's
    type `ft` read where it is declared. -/
theorem selectOn_optApply {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {N : String} {me : Method}
    (hN : OptCase cx p N me) (n : Nat) (t ft : Ty) (g : St)
    (hsig : ∀ g', (evalType cx (n + 14) { pkg := stdPath, file := 1, tenv := [("T", t)] } (.funcType me.sig)).run.run g' =
      (.ok ft, g')) :
    (selectOn cx (n + 16) (.struct_ (stdTy N [t]) []) none "Apply").run.run g =
      (.ok (optApplyFn N t ft g.cells.size),
        { g with cells := g.cells.push (.struct_ (stdTy N [t]) []), types := g.types.push (stdTy N [t]) }) := by
  have h1 := h.pkg; have hm := hN.meth
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hm
  obtain ⟨hr1, hr2, -⟩ := hN.recv
  have hk : (toString N ++ toString "." ++ toString "Apply") = N ++ ".Apply" := by
    show N ++ "." ++ "Apply" = N ++ ".Apply"
    rw [String.append_assoc]; rfl
  have hms : methodSet cx (stdTy N [t]) "Apply" = some (stdPath, N, [t], me) := by
    simp [methodSet, methodOf, stdTy, h1, hk, hm, hr2]
  rw [show n + 16 = (n + 15) + 1 from rfl, selectOn.eq_def]
  simp only [grun_bind]
  have hf : (field? cx (n + 15) (.struct_ (stdTy N [t]) []) "Apply").run.run g = (.ok none, g) := by
    rw [field?.eq_2]
    simp only [grun_bind, show n + 14 = (n + 11) + 3 from rfl, underlying_optCase h.toStdOK N hN.loc hN.ty (n + 11) t g]
    rfl
  rw [hf]
  simp only [Val.ty, hms]
  simp only [pure_bind]
  rw [show n + 15 = (n + 14) + 1 from rfl, boundMethod.eq_def]
  simp only [grun_bind, alloc, allocAs_run]
  have hmo : methodOf cx stdPath N "Apply" = some me := by simp [methodOf, h1, hk, hm]
  simp only [hmo, hr1, hN.file, bindTParams, fieldListNames, List.map_cons, List.map_nil, List.flatMap_cons,
    List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil, bne_self_eq_false, Bool.false_eq_true,
    ite_false, run_pureM, List.zip_cons_cons, List.zip_nil_right]
  simp only [pure_bind, grun_bind, hsig]
  rfl


/-- **`std.N[te]{}.Apply(las)`** in `main`: the receiver saved in a new cell, then the
    arguments, then the method value called on them. -/
theorem evalExpr_optCall {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {N : String} {me : Method}
    (hN : OptCase cx p N me) (n : Nat) (env : Env) (te : Expr) (t ft : Ty) (las : List Expr) (g : St)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk : (evalType cx (n + 12) env te).run.run g = (.ok t, g))
    (hsig : ∀ g', (evalType cx (n + 14) { pkg := stdPath, file := 1, tenv := [("T", t)] } (.funcType me.sig)).run.run g' =
      (.ok ft, g')) :
    (evalExpr cx (n + 20) env (.call (.selector (.composite (some (.index (stdSel N) [te])) []) "Apply") las false)).run.run g =
      (do let vs ← evalArgs cx (n + 18) env las
          Val.single (← callValue cx (n + 18) (optApplyFn N t ft g.cells.size) vs false)).run.run
        { g with cells := g.cells.push (.struct_ (stdTy N [t]) []), types := g.types.push (stdTy N [t]) } := by
  have hty : (typeOf? cx (n + 18) env (.selector (.composite (some (.index (stdSel N) [te])) []) "Apply")).run.run g =
      (.ok none, g) := by
    unfold typeOf?; rfl
  have hdf : (declaredFunc? cx (n + 18) env (.selector (.composite (some (.index (stdSel N) [te])) []) "Apply")).run.run g =
      (.ok none, g) := by
    unfold declaredFunc?; rfl
  rw [show n + 20 = (n + 19) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [grun_bind, evalCall.eq_2]
  simp only [grun_bind, hty]
  rw [hdf]
  simp only [grun_bind]
  rw [show n + 18 = (n + 17) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [show n + 17 = (n + 16) + 1 from rfl, selector.eq_def]
  simp only [grun_bind]
  rw [operand_value cx (n + 15) env _ (.inr ⟨_, _, rfl⟩) g, grun_bind,
    show n + 15 = (n + 10) + 5 from rfl, evalExpr_optCaseLit h hN (n + 10) env te t g hq himp
      hk]
  simp only [run_pureM]
  rw [selectOn_optApply h hN n t ft g hsig]
  simp only []
  generalize StateT.run (ExceptT.run (evalArgs cx (n + 16 + 1 + 1) env las)) _ = r1
  rcases r1 with ⟨_ | vs, g'⟩ <;> rfl


/-- **The method value `std.N[t]{}.Apply` called**, its receiver in its cell: `Apply` runs
    in `std`'s file with `T` bound to `t`. -/
theorem callValue_optApply {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {N : String} {me : Method}
    (hN : OptCase cx p N me) (n : Nat) (t ft : Ty) (cell : Nat) (vs : List Val) (g : St)
    (hcell : g.cells[cell]? = some (.struct_ (stdTy N [t]) [])) :
    (callValue cx (n + 2) (optApplyFn N t ft cell) vs false).run.run g =
      (callBody cx n (optEnv t) me.sig me.body (some ("_", .struct_ (stdTy N [t]) [])) vs false).run.run g := by
  have h1 := h.pkg; have hm := hN.meth
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hm
  obtain ⟨hr1, hr2, hr3⟩ := hN.recv
  have hk : (toString N ++ toString "." ++ toString "Apply") = N ++ ".Apply" := by
    show N ++ "." ++ "Apply" = N ++ ".Apply"
    rw [String.append_assoc]; rfl
  have hmo : methodOf cx stdPath N "Apply" = some me := by simp [methodOf, h1, hk, hm]
  rw [callValue.eq_def]
  simp only [optApplyFn, hmo, grun_bind, loadCell, gget_run, hcell, run_pureM]
  rw [callMethod.eq_def]
  simp [hr1, hr2, hr3, hN.file, optEnv]

/-- `Some.Apply`'s Go type at `t`: `func(t) Option[t]`. -/
theorem evalType_someSig {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (g : St) :
    (evalType cx (n + 5) { pkg := stdPath, file := 1, tenv := [("T", t)] } (.funcType someApplyMethod.sig)).run.run g =
      (.ok (.func_ [t] [optTy t] false), g) := by
  have h1 := evalType_tp cx (n + 2) { pkg := stdPath, file := 1, tenv := [("T", t)] } "T" t g (by simp [Env.lookup]) (by simp)
  have h2 := evalType_optE h n { pkg := stdPath, file := 1, tenv := [("T", t)] } t g rfl (by simp [Env.lookup])
    (by simp [Env.lookup]) (by simp)
  rw [show n + 5 = (n + 4) + 1 from rfl]
  unfold evalType
  simp only [someApplyMethod, someApplySig, fieldTypes, List.flatMap_cons, List.flatMap_nil, List.isEmpty_nil,
    List.isEmpty_cons, ite_true, ite_false, Bool.false_eq_true, List.map_cons, List.map_nil, List.append_nil,
    List.mapM_cons, List.mapM_nil, grun_bind, run_pureM, h1, h2]

/-- `None.Apply`'s Go type at `t`: `func() Option[t]`. -/
theorem evalType_noneSig {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (g : St) :
    (evalType cx (n + 5) { pkg := stdPath, file := 1, tenv := [("T", t)] } (.funcType noneApplyMethod.sig)).run.run g =
      (.ok (.func_ [] [optTy t] false), g) := by
  have h2 := evalType_optE h n { pkg := stdPath, file := 1, tenv := [("T", t)] } t g rfl (by simp [Env.lookup])
    (by simp [Env.lookup]) (by simp)
  rw [show n + 5 = (n + 4) + 1 from rfl]
  unfold evalType
  simp only [noneApplyMethod, noneApplySig, fieldTypes, List.flatMap_cons, List.flatMap_nil, List.isEmpty_nil,
    List.isEmpty_cons, ite_true, ite_false, Bool.false_eq_true, List.map_cons, List.map_nil, List.append_nil,
    List.mapM_cons, List.mapM_nil, grun_bind, run_pureM, h2]


/-- **`std.None[te]{}.Apply()` in `main`**, `te` of type `t`: one step, `None`. -/
theorem noneCall_go {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (m : Nat) (env : Env) (te : Expr) (t : Ty) (z : Val)
    (hz : ZeroAt cx t z) (g : St) (j : Nat) (hj : g.steps = j + 1)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk : (evalType cx (m + 22) env te).run.run g = (.ok t, g)) :
    ∃ g', (evalExpr cx (m + 30) env (.call (.selector (.composite (some (.index (stdSel "None") [te])) []) "Apply") [] false)).run.run g =
      (.ok (optV t z 0), g') ∧ GFrame g g' ∧ g'.steps = j := by
  have hc := evalExpr_optCall h (optCase_none h) (m + 10) env te t (.func_ [] [optTy t] false) [] g hq himp hk
    (fun g' => evalType_noneSig h (m + 19) t g')
  rw [hc, grun_bind, show m + 10 + 18 = (m + 27) + 1 from rfl, evalArgs_nil]
  simp only []
  let r : Val := .struct_ (stdTy "None" [t]) []
  let gp : St := { g with cells := g.cells.push r, types := g.types.push (stdTy "None" [t]) }
  have hcv := callValue_optApply h (optCase_none h) (m + 26) t (.func_ [] [optTy t] false) g.cells.size [] gp
    (by simp [gp, r])
  have hcb := callBody_noneApply h m t r z hz gp j (by simp [gp, hj])
  simp only [noneApplyMethod] at hcv
  rw [show m + 26 + 2 = m + 27 + 1 from rfl, hcb] at hcv
  refine ⟨_, bind_single_ok _ _ _ _ hcv, ?_, rfl⟩
  exact gframe_trans (gframe_push g r _) (gframe_trans (gframe_push gp r r.ty) (gframe_refl' _ j (by simp [gp, hj])))

/-- **`std.Some[te]{}.Apply(arg)` in `main`**, `te` of type `t`, `arg` (run after the
    receiver is saved) giving a plain `w` of type `t` and leaving `j + 2` steps: `Some(w)`,
    `j` steps left. -/
theorem someCall_go {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (m : Nat) (env : Env) (te : Expr) (t : Ty) (w z : Val)
    (hw : Plain w t) (hz : ZeroAt cx t z) (arg : Expr) (g g1 : St) (j : Nat)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk : (evalType cx (m + 22) env te).run.run g = (.ok t, g))
    (ha : (evalArgs cx (m + 28) env [arg]).run.run
      { g with cells := g.cells.push (.struct_ (stdTy "Some" [t]) []), types := g.types.push (stdTy "Some" [t]) } =
        (.ok [w], g1))
    (hf : GFrame { g with cells := g.cells.push (.struct_ (stdTy "Some" [t]) []), types := g.types.push (stdTy "Some" [t]) } g1)
    (hcell : g1.cells[g.cells.size]? = some (.struct_ (stdTy "Some" [t]) []))
    (hj : g1.steps = j + 2) :
    ∃ g', (evalExpr cx (m + 30) env (.call (.selector (.composite (some (.index (stdSel "Some") [te])) []) "Apply") [arg] false)).run.run g =
      (.ok (optV t w 1), g') ∧ GFrame g g' ∧ g'.steps = j := by
  have hc := evalExpr_optCall h (optCase_some h) (m + 10) env te t (.func_ [t] [optTy t] false) [arg] g hq himp hk
    (fun g' => evalType_someSig h (m + 19) t g')
  rw [hc, grun_bind, show m + 10 + 18 = m + 28 from rfl, ha]
  simp only []
  let r : Val := .struct_ (stdTy "Some" [t]) []
  have hcv := callValue_optApply h (optCase_some h) (m + 26) t (.func_ [t] [optTy t] false) g.cells.size [w] g1 hcell
  have hcb := callBody_someApply h m t r w z hw hz g1 j hj
  simp only [someApplyMethod] at hcv
  rw [hcb] at hcv
  refine ⟨_, bind_single_ok _ _ _ _ hcv, ?_, rfl⟩
  refine gframe_trans (gframe_push g r _) (gframe_trans hf ?_)
  refine gframe_trans (gframe_push g1 r r.ty) (gframe_trans (gframe_push _ w t) (gframe_trans (gframe_push _ w t) ?_))
  exact gframe_refl' _ j (by simp [hj])


/-! ## `Unapply`'s body -/

/-- **An environment `Unapply`'s body runs in**: `main`'s file `fi`, no generic parameter,
    `v` the only local, in cell `cell`. -/
structure UEnv (env : Env) (fi cell : Nat) : Prop where
  pkg : env.pkg = "main"
  file : env.file = fi
  tenv : env.tenv = []
  iota : env.iota = none
  v : env.lookup "v" = some cell
  other : ∀ x, x ≠ "v" → env.lookup x = none

/-- **An environment of `main`'s file `fi`** with no generic parameter and no local but
    possibly `v`: where `Unapply`'s types are read. -/
structure MEnv (env : Env) (fi : Nat) : Prop where
  pkg : env.pkg = "main"
  file : env.file = fi
  tenv : env.tenv = []
  other : ∀ x, x ≠ "v" → env.lookup x = none

theorem UEnv.menv {env : Env} {fi cell : Nat} (h : UEnv env fi cell) : MEnv env fi := ⟨h.pkg, h.file, h.tenv, h.other⟩

theorem uenv_push {env : Env} {fi cell : Nat} (h : UEnv env fi cell) : UEnv env.push fi cell :=
  ⟨h.pkg, h.file, h.tenv, h.iota, by rw [Env.lookup_push]; exact h.v,
    fun x hx => by rw [Env.lookup_push]; exact h.other x hx⟩

theorem menv_importOf {cx : Ctx} {env : Env} {fi : Nat} (h : MEnv env fi) (x : String) :
    importOf cx env x = importOf cx (mainEnv fi) x := by
  simp [importOf, h.pkg, h.file, mainEnv]

theorem menv_nameOwner {cx : Ctx} {env : Env} {fi : Nat} (h : MEnv env fi) (x : String) :
    nameOwner cx env x = nameOwner cx (mainEnv fi) x := by
  unfold nameOwner; simp [h.pkg, h.file, mainEnv]

theorem uenv_importOf {cx : Ctx} {env : Env} {fi cell : Nat} (h : UEnv env fi cell) (x : String) :
    importOf cx env x = importOf cx (mainEnv fi) x := by
  simp [importOf, h.pkg, h.file, mainEnv]

theorem uenv_nameOwner {cx : Ctx} {env : Env} {fi cell : Nat} (h : UEnv env fi cell) (x : String) :
    nameOwner cx env x = nameOwner cx (mainEnv fi) x := by
  unfold nameOwner; simp [h.pkg, h.file, mainEnv]

/-- A base kind's type named in `Unapply`'s body. -/
theorem evalType_bk {cx : Ctx} {pm : PkgCtx} {fi : Nat} (hm : MainOK cx pm fi) {env : Env}
    (hu : MEnv env fi) (n : Nat) (b : BKind) (g : St) :
    (evalType cx (n + 2) env (bkE b)).run.run g = (.ok (bTy b), g) := by
  have hb : b.kind.base = true := by cases b <;> rfl
  exact evalType_kind cx n env b.kind g hb (hu.other _ (by cases b <;> decide)) hu.tenv
    (by rw [menv_nameOwner hu]; exact nameOwner_main hm hb)

/-- **The payload's type** named in `Unapply`'s body: `K`, or `std.Tuple[K1, K2]`. -/
theorem evalType_payload {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} (hm : MainOK cx pm fi)
    {env : Env} (hu : MEnv env fi) (n : Nat) (fl : List (String × BKind)) (hfl : PayloadOK fl) (g : St) :
    (evalType cx (n + 4) env (payloadE fl)).run.run g = (.ok (payloadTy fl), g) := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    exact evalType_bk hm hu (n + 2) b g
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    exact evalType_std2 h.toStdOK "Tuple" 2 _ _ (by simp [tupleSpec]) h.tup n env _ _ _ _ g
      (hu.other _ (by decide)) (by rw [menv_importOf hu]; exact hm.imp) (evalType_bk hm hu n b1 g) (evalType_bk hm hu n b2 g)


/-- A field value of a `BKind` is plain. -/
theorem plain_baseGo {b : BKind} {v : Spec.Val} (hv : BVal b v) : Plain (baseGo v) (bTy b) := by
  obtain ⟨hk, -⟩ := hv
  cases b <;> cases v <;> simp [valKind, BKind.kind] at hk <;>
    exact ⟨rfl, rfl, rfl, (fun _ h => by cases h), rfl⟩

/-- The index of `F` among a list of distinct names holding it at `i`. -/
theorem findIdx_name : ∀ {fl : List (String × BKind)}, (fl.map (·.1)).Nodup → ∀ {i : Nat} {F : String} {b : BKind},
    fl[i]? = some (F, b) → fl.findIdx? (·.1 == F) = some i
  | [], _, _, _, _, h => by simp at h
  | (y, c) :: fl, hn, 0, F, b, h => by
    simp only [List.getElem?_cons_zero, Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    simp [List.findIdx?_cons]
  | (y, c) :: fl, hn, i + 1, F, b, h => by
    simp only [List.getElem?_cons_succ] at h
    simp only [List.map_cons, List.nodup_cons] at hn
    have hyF : y ≠ F := fun e => hn.1 (by subst e; exact List.mem_map.mpr ⟨_, List.mem_of_getElem? h, rfl⟩)
    have ih := findIdx_name hn.2 h
    simp [List.findIdx?_cons, hyF, ih]

/-- The state after `x.Get()` of an `Immutable[t]` value `iv`: its step, two cells. -/
def getSt (g : St) (k : Nat) (iv : Val) (it : Ty) : St :=
  { g with steps := k, cells := (g.cells.push iv).push iv, types := (g.types.push it).push it }

/-- **`v.F.Get()`, `v` a value of case `C` (fields `fl`, values `vs`) and `F` its `i`-th
    field**: the field's Go value, `Get`'s step and two cells. -/
theorem vGet_go {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) (n : Nat) (env : Env) (cell : Nat)
    (hl : env.lookup "v" = some cell) (fl : List (String × BKind)) (vs : List Spec.Val) (tag : Nat)
    (hfn : (fl.map (·.1)).Nodup) (hag : ∀ y b, (y, b) ∈ fl → (slotsOf cs).lookup y = some b)
    (i : Nat) (F : String) (b : BKind) (hF : fl[i]? = some (F, b)) (hbv : BVal b (vs.getD i .unit))
    (g : St) (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs tag))) (k : Nat)
    (hk : g.steps = k + 1) :
    (evalExpr cx (n + 17) env (vGet F)).run.run g =
      (.ok (baseGo (vs.getD i .unit)), getSt g k (.struct_ (immTy (bTy b)) [baseGo (vs.getD i .unit)]) (immTy (bTy b))) := by
  obtain ⟨i', hi', hws⟩ := sealedWs_slot hnd (hag F b (List.mem_of_getElem? hF))
  have hp := plain_baseGo hbv
  have hsel := (selValS_go hs h n env (.ident "v") F i' rfl g
    (fun x hx => by cases hx; exact ⟨cell, _, hl, hc, (fun _ h => by cases h), by decide⟩) hi').1
  refine hsel _ (bTy b) _ g k (evalExpr_local cx (n + 10) env "v" cell _ g hl hc (fun _ h => by cases h) (by decide)) ?_ hk
    hp.ty hp.mat hp.res
  rw [hws fl vs tag]
  simp [slotGo, findIdx_name hfn hF, bTy]


/-- The state after `std.NewImmutable(v.F.Get())`: `Get`'s and `NewImmutable`'s steps and cells. -/
def newGetSt (g : St) (k : Nat) (w : Val) (t : Ty) : St :=
  let g1 := getSt g k (.struct_ (immTy t) [w]) (immTy t)
  { g1 with cells := g1.cells.push w, types := g1.types.push t }

/-- **`std.NewImmutable(v.F.Get())`**: `Immutable[K]{value: w}` of the field's value `w`, two steps. -/
theorem newImmGet_go {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) (n : Nat) (env : Env) (cell : Nat)
    (hl : env.lookup "v" = some cell) (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (fl : List (String × BKind)) (vs : List Spec.Val) (tag : Nat)
    (hfn : (fl.map (·.1)).Nodup) (hag : ∀ y b, (y, b) ∈ fl → (slotsOf cs).lookup y = some b)
    (i : Nat) (F : String) (b : BKind) (hF : fl[i]? = some (F, b)) (hbv : BVal b (vs.getD i .unit))
    (g : St) (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs tag))) (k : Nat)
    (hk : g.steps = k + 2) :
    (evalExpr cx (n + 22) env (.call newImmSel [vGet F] false)).run.run g =
      (.ok (.struct_ (immTy (bTy b)) [baseGo (vs.getD i .unit)]), newGetSt g k (baseGo (vs.getD i .unit)) (bTy b)) := by
  have hp := plain_baseGo hbv
  have hgr : genericRef? cx env (vGet F) = none := rfl
  rw [show n + 22 = (n + 21) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [grun_bind, show n + 21 = (n + 19) + 2 from rfl, evalCall_newImm hs (n + 19) env (vGet F) g hq himp hgr, grun_bind]
  have hargs : (evalArgs cx (n + 19 + 1) env [vGet F]).run.run g =
      (.ok [baseGo (vs.getD i .unit)], getSt g (k + 1) (.struct_ (immTy (bTy b)) [baseGo (vs.getD i .unit)]) (immTy (bTy b))) := by
    rw [show n + 19 + 1 = (n + 18) + 2 - 1 + 1 from rfl]
    rw [evalArgs.eq_2]
    simp only [grun_bind]
    rw [show n + 18 + 2 - 1 = (n + 2) + 17 from rfl,
      vGet_go hs h hnd (n + 2) env cell hl fl vs tag hfn hag i F b hF hbv g hc (k + 1) (by omega)]
    simp only [hp.res]
    rfl
  rw [hargs]
  simp only []
  have hz : ∀ g', (zero cx (n + 9 + 4) (bTy b)).run.run g' = (.ok b.zero, g') := fun g' => by
    have := zero_base cx (n + 11) b.kind (by cases b <;> rfl) g'
    simpa [zeroOf_bkind, bTy] using this
  have hcv := callValue_newImm_plain hs (n + 9) (.func_ [] [] false) (bTy b) (baseGo (vs.getD i .unit)) b.zero hp hz
    (getSt g (k + 1) (.struct_ (immTy (bTy b)) [baseGo (vs.getD i .unit)]) (immTy (bTy b))) k (by simp [getSt])
  rw [show n + 19 + 1 = n + 9 + 11 from rfl, hcv]
  rfl


theorem gframe_newGetSt (g : St) (k : Nat) (hk : k ≤ g.steps) (w : Val) (t : Ty) : GFrame g (newGetSt g k w t) :=
  gframe_trans (gframe_push g (.struct_ (immTy t) [w]) (immTy t))
    (gframe_trans (gframe_push _ (.struct_ (immTy t) [w]) (immTy t))
      (gframe_trans (gframe_refl' _ k hk) (gframe_push _ w t)))

/-- **The pair `std.Tuple[K1, K2]{V1: std.NewImmutable(v.F1.Get()), V2: std.NewImmutable(v.F2.Get())}`**
    of `v`'s two fields: four steps. -/
theorem tupleLit_go {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {fiU cell : Nat} (hm : MainOK cx pm fiU)
    {env : Env} (hu : UEnv env fiU cell) (n : Nat)
    (F1 F2 : String) (b1 b2 : BKind) (vs : List Spec.Val) (tag : Nat) (hfn : F1 ≠ F2)
    (hag : ∀ y b, (y, b) ∈ [(F1, b1), (F2, b2)] → (slotsOf cs).lookup y = some b)
    (hbv : BVals [(F1, b1), (F2, b2)] vs)
    (g : St) (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs [(F1, b1), (F2, b2)] vs tag)))
    (k : Nat) (hk : g.steps = k + 4) :
    ∃ g', (evalExpr cx (n + 30) env (payload [(F1, b1), (F2, b2)])).run.run g =
      (.ok (payloadV [(F1, b1), (F2, b2)] vs), g') ∧ GFrame g g' ∧ g'.steps = k := by
  have hq : env.lookup "std" = none := hu.other _ (by decide)
  have himp : importOf cx env "std" = some stdPath := by rw [uenv_importOf hu]; exact hm.imp
  have hfnd : ([(F1, b1), (F2, b2)].map (·.1)).Nodup := by simp [hfn]
  have hb1 := bvals_get hbv 0 F1 b1 rfl
  have hb2 := bvals_get hbv 1 F2 b2 rfl
  have he := evalType_payload h hm hu.menv (n + 25) [(F1, b1), (F2, b2)] (Or.inr rfl) g
  simp only [payload, payloadE, List.map_cons, List.map_nil, List.zipIdx_cons, List.zipIdx_nil] at he ⊢
  rw [evalExpr.eq_def]
  simp only
  rw [grun_bind, show n + 29 = n + 25 + 4 from rfl, he]
  simp only []
  rw [show n + 25 + 4 = (n + 28) + 1 from rfl, composite.eq_def]
  simp only [payloadTy, List.map_cons, List.map_nil, grun_bind, show n + 28 = (n + 21) + 7 from rfl,
    underlying_tuple h (n + 21) (bTy b1) (bTy b2) g]
  simp only [tupFieldTys, List.mapM_cons, List.mapM_nil, grun_bind]
  rw [show n + 21 + 7 = (n + 22) + 6 from rfl, zero_immB h.toStdOK (n + 22) b1 g]
  simp only []
  rw [zero_immB h.toStdOK (n + 22) b2 g]
  simp only [List.forIn_cons, List.forIn_nil, run_pureM]
  have hv1 : "V" ++ toString (0 + 1) = "V1" := by decide
  have hv2 : "V" ++ toString (0 + 1 + 1) = "V2" := by decide
  have hf1 : List.findIdx? (fun x => x.fst == "V" ++ toString (0 + 1)) [("V1", immTy (bTy b1)), ("V2", immTy (bTy b2))] = some 0 := by
    rw [hv1]; simp [List.findIdx?_cons]
  have hf2 : List.findIdx? (fun x => x.fst == "V" ++ toString (0 + 1 + 1)) [("V1", immTy (bTy b1)), ("V2", immTy (bTy b2))] = some 1 := by
    rw [hv2]; simp [List.findIdx?_cons]
  simp only [hf1, hf2, grun_bind]
  have hN1 := newImmGet_go h.toStdOK hT hnd (n + 6) env cell hu.v hq himp _ vs tag hfnd hag 0 F1 b1 rfl hb1 g hc (k + 2)
    (by omega)
  rw [show n + 22 + 6 = n + 6 + 22 from rfl, hN1]
  simp only []
  let g1 := newGetSt g (k + 2) (baseGo (vs.getD 0 .unit)) (bTy b1)
  have hf1' : GFrame g g1 := gframe_newGetSt g (k + 2) (by omega) _ _
  have hc1 := convert_same cx (n + 27) (.struct_ (immTy (bTy b1)) [baseGo (vs.getD 0 .unit)]) g1 rfl
  simp only [Val.ty] at hc1
  have hg0 : ([("V1", immTy (bTy b1)), ("V2", immTy (bTy b2))][0]!).snd = immTy (bTy b1) := rfl
  have hg1 : ([("V1", immTy (bTy b1)), ("V2", immTy (bTy b2))][1]!).snd = immTy (bTy b2) := rfl
  rw [hg0, show n + 6 + 22 = (n + 27) + 1 from rfl, hc1]
  simp only [run_pureM, grun_bind]
  have hN2 := newImmGet_go h.toStdOK hT hnd (n + 6) env cell hu.v hq himp _ vs tag hfnd hag 1 F2 b2 rfl hb2 g1
    (pre_get hf1'.1 hc) k (by simp [g1, newGetSt, getSt])
  rw [show n + 27 + 1 = n + 6 + 22 from rfl, hN2]
  simp only []
  let g2 := newGetSt g1 k (baseGo (vs.getD 1 .unit)) (bTy b2)
  have hc2 := convert_same cx (n + 27) (.struct_ (immTy (bTy b2)) [baseGo (vs.getD 1 .unit)]) g2 rfl
  simp only [Val.ty] at hc2
  rw [hg1, show n + 6 + 22 = (n + 27) + 1 from rfl, hc2]
  refine ⟨g2, rfl, gframe_trans hf1' (gframe_newGetSt g1 k (by simp [g1, newGetSt, getSt]) _ _), rfl⟩


/-- The steps the payload's evaluation takes: one `Get`, or two `Get`s and two `NewImmutable`s. -/
def payloadSteps (fl : List (String × BKind)) : Nat := if fl.length = 1 then 1 else 4

/-- The facts about a case `Unapply` reads of its value: its fields distinct, each at its
    slot's kind, each value of its kind. -/
structure CaseVals (cs : Cases) (fl : List (String × BKind)) (vs : List Spec.Val) : Prop where
  nodup : (fl.map (·.1)).Nodup
  agree : ∀ y b, (y, b) ∈ fl → (slotsOf cs).lookup y = some b
  vals : BVals fl vs

/-- **The payload `Unapply` puts in its `Some`**, of a value of its case: `payloadV`. -/
theorem payload_go {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {fiU cell : Nat} (hm : MainOK cx pm fiU)
    {env : Env} (hu : UEnv env fiU cell) (n : Nat) (fl : List (String × BKind)) (hfl : PayloadOK fl)
    (vs : List Spec.Val) (tag : Nat) (hcv : CaseVals cs fl vs)
    (g : St) (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs tag)))
    (k : Nat) (hk : g.steps = k + payloadSteps fl) :
    ∃ g', (evalExpr cx (n + 30) env (payload fl)).run.run g = (.ok (payloadV fl vs), g') ∧ GFrame g g' ∧ g'.steps = k := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    have := vGet_go h.toStdOK hT hnd (n + 13) env cell hu.v [(F, b)] vs tag hcv.nodup hcv.agree 0 F b rfl
      (bvals_get hcv.vals 0 F b rfl) g hc k (by simpa [payloadSteps] using hk)
    refine ⟨_, this, gframe_trans (gframe_push _ _ _) (gframe_trans (gframe_push _ _ _) (gframe_refl' _ k ?_)), rfl⟩
    simp [hk, payloadSteps]
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    have hne : F1 ≠ F2 := by have := hcv.nodup; simp at this; exact this
    exact tupleLit_go h hT hnd hm hu n F1 F2 b1 b2 vs tag hne hcv.agree hcv.vals g hc k (by simpa [payloadSteps] using hk)

/-- The payload is plain, of its type. -/
theorem plain_payload {fl : List (String × BKind)} (hfl : PayloadOK fl) {vs : List Spec.Val} (hb : BVals fl vs) :
    Plain (payloadV fl vs) (payloadTy fl) := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    exact plain_baseGo (bvals_get hb 0 F b rfl)
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    exact ⟨rfl, rfl, rfl, (fun _ h => by cases h), rfl⟩

/-- The zero value of the payload's type, at every fuel from `8` on. -/
theorem zeroAt_payload {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {fl : List (String × BKind)} (hfl : PayloadOK fl) :
    ZeroAt cx (payloadTy fl) (payloadZ fl) := fun m g => zero_payload h m fl hfl g


/-- The facts about the tag constant `_T_C` `Unapply`'s test reads. -/
structure TagOK (pm : PkgCtx) (T C : String) (tag : Nat) : Prop where
  const : ∃ fiK i, pm.objs.get? (tagName T C) = some (.const fiK (some (.ident "uint8")) (some (.intLit tag)) i)
  tag256 : tag < 256
  tagNm : tagName T C ≠ "_"
  tagV : tagName T C ≠ "v"

/-- **`v._variant == _T_C` in `Unapply`'s body.** -/
theorem isCase_u {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    (ht : TagOK pm T C tag) {fiU cell : Nat} {env : Env} (hu : UEnv env fiU cell) (n : Nat)
    (fl : List (String × BKind)) (vs : List Spec.Val) (t' : Nat) (g : St)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs t'))) :
    (evalExpr cx (n + 14) env (isCaseE T C)).run.run g = (.ok (.bool (.untyped .bool) ((t' : Int) == tag)), g) := by
  obtain ⟨fiK, i, hK⟩ := ht.const
  exact evalExpr_isCase hs h hnd n env C tag fiK i hK ht.tag256 ht.tagNm hu.pkg (hu.other _ ht.tagV) hu.iota
    cell fl vs t' hu.v g hc

/-- **`Unapply`'s body for a case of no field**: it returns whether the tags are equal. -/
theorem unapplyBody_nullary {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    (ht : TagOK pm T C tag) {fiU cell : Nat} {env : Env} (hu : UEnv env fiU cell) (n : Nat)
    (fl : List (String × BKind)) (vs : List Spec.Val) (t' : Nat) (g : St)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs t'))) :
    (execStmts cx (n + 17) env (unapplyBody T C [])).run.run g =
      (.error (.ret [.bool (.untyped .bool) ((t' : Int) == tag)]), g) := by
  simp only [unapplyBody, List.isEmpty_nil, ite_true]
  rw [show n + 17 = (n + 13) + 4 from rfl, execStmts_ret1 cx (n + 13) env _ g,
    isCase_u hs h hnd ht hu n fl vs t' g hc]
  rfl

/-- **`Unapply`'s body on a value of another case** (one field or two): `None`, one step. -/
theorem unapplyBody_miss {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    (ht : TagOK pm T C tag) {fiU cell : Nat} (hm : MainOK cx pm fiU) {env : Env} (hu : UEnv env fiU cell) (n : Nat)
    (fl : List (String × BKind)) (hfl : PayloadOK fl)
    (fl' : List (String × BKind)) (vs : List Spec.Val) (t' : Nat) (hne : (t' : Int) ≠ tag) (g : St)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl' vs t'))) (k : Nat) (hk : g.steps = k + 1) :
    ∃ g', (execStmts cx (n + 40) env (unapplyBody T C fl)).run.run g =
      (.error (.ret [optV (payloadTy fl) (payloadZ fl) 0]), g') ∧ GFrame g g' ∧ g'.steps = k := by
  have hne' : fl.isEmpty = false := by rcases hfl with h | h <;> cases fl <;> simp_all
  simp only [unapplyBody, hne', Bool.false_eq_true, ite_false]
  rw [show n + 40 = (n + 39) + 1 from rfl, execStmts_cons,
    show n + 39 = (n + 37) + 2 from rfl,
    execStmt_if_false cx (n + 37) env _ _ none g g (.untyped .bool)
      (by rw [show n + 37 + 1 = (n + 24) + 14 from rfl,
        isCase_u h.toStdOK hT hnd ht (uenv_push hu) (n + 24) fl' vs t' g hc]; rw [beq_eq_false_iff_ne.mpr hne])]
  simp only []
  rw [show n + 39 + 1 = (n + 36) + 4 from rfl, execStmts_ret1 cx (n + 36) env _ g]
  obtain ⟨g', hg, hf, hs⟩ := noneCall_go h (n + 7) env (payloadE fl) (payloadTy fl) (payloadZ fl) (zeroAt_payload h hfl) g k hk
    (hu.other _ (by decide)) (by rw [uenv_importOf hu]; exact hm.imp)
    (by rw [show n + 7 + 22 = (n + 25) + 4 from rfl]; exact evalType_payload h hm hu.menv (n + 25) fl hfl g)
  refine ⟨g', ?_, hf, hs⟩
  simp only [optCallee]
  rw [show n + 36 + 1 = n + 7 + 30 from rfl, hg]
  rfl


/-- One argument whose value is a single value. Generic in the argument on purpose: the
    kernel then never unfolds its evaluation (see `bind_single_ok`). -/
theorem evalArgs_one (cx : Ctx) (n : Nat) (env : Env) (a : Expr) (g g' : St) (w : Val)
    (h : (evalExpr cx n env a).run.run g = (.ok w, g')) (hr : w.results = [w]) :
    (evalArgs cx (n + 1) env [a]).run.run g = (.ok [w], g') := by
  rw [evalArgs.eq_2]
  simp only [grun_bind, h, hr]
  rfl

/-- **`Unapply`'s body on a value of its own case** (one field or two): `Some` of the
    payload, `payloadSteps fl + 2` steps. -/
theorem unapplyBody_hit {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    (ht : TagOK pm T C tag) {fiU cell : Nat} (hm : MainOK cx pm fiU) {env : Env} (hu : UEnv env fiU cell) (n : Nat)
    (fl : List (String × BKind)) (hfl : PayloadOK fl) (vs : List Spec.Val) (hcv : CaseVals cs fl vs) (g : St)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" T []) (sealedWs cs fl vs tag))) (k : Nat)
    (hk : g.steps = k + payloadSteps fl + 2) :
    ∃ g', (execStmts cx (n + 40) env (unapplyBody T C fl)).run.run g =
      (.error (.ret [optV (payloadTy fl) (payloadV fl vs) 1]), g') ∧ GFrame g g' ∧ g'.steps = k := by
  have hne' : fl.isEmpty = false := by rcases hfl with h | h <;> cases fl <;> simp_all
  simp only [unapplyBody, hne', Bool.false_eq_true, ite_false]
  rw [show n + 40 = (n + 39) + 1 from rfl, execStmts_cons,
    show n + 39 = (n + 37) + 2 from rfl,
    execStmt_if_true cx (n + 37) env _ _ none g g (.untyped .bool)
      (by rw [show n + 37 + 1 = (n + 24) + 14 from rfl,
        isCase_u h.toStdOK hT hnd ht (uenv_push hu) (n + 24) fl vs tag g hc]; simp)]
  rw [show n + 37 + 1 = (n + 37) + 1 from rfl, execBlock_run,
    show n + 37 = (n + 33) + 4 from rfl, execStmts_ret1 cx (n + 33) env.push.push _ g]
  have hu2 := uenv_push (uenv_push hu)
  let r : Val := .struct_ (stdTy "Some" [payloadTy fl]) []
  let gp : St := { g with cells := g.cells.push r, types := g.types.push (stdTy "Some" [payloadTy fl]) }
  have hfp : GFrame g gp := gframe_push g r _
  obtain ⟨g1, hg1, hf1, hs1⟩ := payload_go h hT hnd hm hu2 (n + 1) fl hfl vs tag hcv gp (pre_get hfp.1 hc) (k + 2)
    (by simp [gp, hk]; omega)
  have hpl := plain_payload hfl hcv.vals
  have ha : (evalArgs cx (n + 4 + 28) env.push.push [payload fl]).run.run gp = (.ok [payloadV fl vs], g1) := by
    rw [show n + 4 + 28 = (n + 1 + 30) + 1 from rfl]
    exact evalArgs_one cx _ env.push.push (payload fl) gp g1 _ hg1 hpl.res
  have hcell : g1.cells[g.cells.size]? = some r := pre_get hf1.1 (by simp [gp])
  obtain ⟨g', hg', hf', hs'⟩ := someCall_go h (n + 4) env.push.push (payloadE fl) (payloadTy fl) (payloadV fl vs)
    (payloadZ fl) hpl (zeroAt_payload h hfl) (payload fl) g g1 k (hu2.other _ (by decide))
    (by rw [uenv_importOf hu2]; exact hm.imp)
    (by rw [show n + 4 + 22 = (n + 22) + 4 from rfl]; exact evalType_payload h hm hu2.menv (n + 22) fl hfl g)
    ha hf1 hcell (by omega)
  refine ⟨g', ?_, hf', hs'⟩
  simp only [optCallee]
  rw [show n + 33 + 1 = n + 4 + 30 from rfl, hg']
  rfl


/-! ## `Unapply` called -/

/-- The environment `Unapply`'s signature is read in: `main`'s file `fi`. -/
def uSigEnv (fi : Nat) : Env := { pkg := "main", file := fi, tenv := [], targs := [] }

/-- The state `Unapply`'s body starts in: its step taken, the receiver's and the parameter's cells. -/
def uBodySt (g : St) (k : Nat) (r w : Val) (T : String) : St :=
  let cs := (g.cells.push r).push w
  let ts := (g.types.push r.ty).push (.named "main" T [])
  { g with steps := k, cells := cs, types := ts, defers := [] :: g.defers }

/-- **`Unapply`'s call, around its body**: one step, the receiver and the parameter `v`
    (the sealed value `w`) in new cells; the body's returned value converted to the
    result's type. -/
theorem callBody_unapply {cx : Ctx} {pm : PkgCtx} {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (n : Nat) (fiU : Nat) (fl : List (String × BKind)) (body : List Stmt)
    (r : Val) (ws : List Val) (g : St) (k : Nat) (hk : g.steps = k + 1) (rt : Ty) (rr rv : Val) (g2 : St)
    (hr : ∀ g', (evalType cx (n + 9) (uSigEnv fiU) (unapplyResE fl)).run.run g' = (.ok rt, g'))
    (hb : (execStmts cx (n + 9) ((uSigEnv fiU).push.bind "v" (g.cells.size + 1)) body).run.run
      (uBodySt g k r (.struct_ (.named "main" T []) ws) T) = (.error (.ret [rr]), g2))
    (hd : g2.defers = [] :: g.defers)
    (hcv : ∀ g', (convert cx (n + 9) rt rr).run.run g' = (.ok rv, g')) :
    (callBody cx (n + 10) (uSigEnv fiU) (unapplySig T fl) (some body) (some ("_", r))
        [.struct_ (.named "main" T []) ws] false).run.run g =
      (.ok [rv], { g2 with defers := g.defers }) := by
  have hTy : ∀ g', (evalType cx (n + 9) (uSigEnv fiU) (.ident T)).run.run g' = (.ok (.named "main" T []), g') :=
    fun g' => evalType_declMain hT.pkg hT.decl (n + 7) (uSigEnv fiU) rfl (by simp [uSigEnv, Env.lookup]) rfl g'
  have hcw : ∀ g', (convert cx (n + 9) (.named "main" T []) (.struct_ (.named "main" T []) ws)).run.run g' =
      (.ok (.struct_ (.named "main" T []) ws), g') := fun g' => convert_same cx (n + 8) _ g' rfl
  rw [show n + 10 = (n + 9).succ from rfl, unapplySig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [alloc, allocAs_run]
  have hbind : ∀ (e : Env) (cl : Nat), e.bind "_" cl = e := fun e cl => by simp [Env.bind]
  simp only [hbind]
  simp only [List.flatMap_cons, List.isEmpty_cons, List.isEmpty_nil, Bool.false_eq_true, ite_false, ite_true,
    List.map_cons, List.map_nil, List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil,
    bne_self_eq_false, List.zip_cons_cons, List.zip_nil_right, List.forIn_cons, List.forIn_nil,
    grun_bind, hTy, hr, hcw, allocAs_run, List.mapM_cons, List.mapM_nil, run_pureM, emptyStr_isEmpty,
    Bool.not_true, gtryCatch, gget_run, gmodify_run]
  simp only [uBodySt] at hb
  simp only [Array.size_push]
  rw [hb]
  simp [hcv, gget_run, gmodify_run, grun_bind, id_pure, hd]
  rfl


/-- `Unapply`'s result type: `bool`, or `std.Option[P]`. -/
def unapplyResTy (fl : List (String × BKind)) : Ty := if fl.isEmpty then .bool else optTy (payloadTy fl)

theorem menv_uSig (fi : Nat) : MEnv (uSigEnv fi) fi := ⟨rfl, rfl, rfl, fun _ _ => by simp [uSigEnv, Env.lookup]⟩

/-- **`Unapply`'s result type**, read where it is declared. -/
theorem evalType_unapplyRes {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} (hm : MainOK cx pm fi)
    {env : Env} (hu : MEnv env fi) (n : Nat) (fl : List (String × BKind)) (hfl : fl = [] ∨ PayloadOK fl) (g : St) :
    (evalType cx (n + 8) env (unapplyResE fl)).run.run g = (.ok (unapplyResTy fl), g) := by
  rcases hfl with rfl | hfl
  · simpa [unapplyResE, unapplyResTy, bkE, bTy, BKind.kind, kindName, kindTy] using evalType_bk hm hu (n + 6) .bool g
  · have hne : fl.isEmpty = false := by rcases hfl with h | h <;> cases fl <;> simp_all
    simp only [unapplyResE, unapplyResTy, hne, Bool.false_eq_true, ite_false]
    exact evalType_std1 h.toStdOK "Option" 1 _ h.opt (n + 4) env _ _ g (hu.other _ (by decide))
      (by rw [menv_importOf hu]; exact hm.imp) (evalType_payload h hm hu (n + 2) fl hfl g)

/-- The method value `C{}.Unapply`, its receiver in cell `cell`. -/
def unapplyFn (T C : String) (rt : Ty) (cell : Nat) : Val :=
  .func_ (.func_ [.named "main" T []] [rt] false) (some (.method "main" C "Unapply" [] cell))

/-- **`main` declares case `C`'s `Unapply`** (in file `fiU`), and the case's type. -/
structure UnapplyDeclOK (cx : Ctx) (pm : PkgCtx) (T C : String) (fl : List (String × BKind)) : Prop where
  ty : ∃ fiC, StructOK cx pm fiC C .nil
  method : ∃ fiU, MainOK cx pm fiU ∧ methodOf cx "main" C "Unapply" = some (unapplyMethod fiU T C fl)
  shape : fl = [] ∨ PayloadOK fl

/-- **`C{}.Unapply`, the method value**: the receiver `C{}` saved in a new cell. -/
theorem selectOn_unapply {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {T C : String} {fl : List (String × BKind)}
    (hd : UnapplyDeclOK cx pm T C fl) {fi : Nat} {cs : Cases} (hT : SealedOK cx pm fi T cs) (n : Nat) (g : St) :
    (selectOn cx (n + 16) (.struct_ (.named "main" C []) []) none "Unapply").run.run g =
      (.ok (unapplyFn T C (unapplyResTy fl) g.cells.size),
        { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) }) := by
  obtain ⟨fiC, hC⟩ := hd.ty
  obtain ⟨fiU, hmU, hme⟩ := hd.method
  have hms : methodSet cx (.named "main" C []) "Unapply" = some ("main", C, [], unapplyMethod fiU T C fl) := by
    simp [methodSet, hme, unapplyMethod]
  have hf : (field? cx (n + 15) (.struct_ (.named "main" C []) []) "Unapply").run.run g = (.ok none, g) := by
    rw [field?.eq_2]
    simp only [grun_bind, show n + 14 = (n + 7) + 7 from rfl, underlying_main h.toStdOK hC (n + 7) g]
    rfl
  rw [show n + 16 = (n + 15) + 1 from rfl, selectOn.eq_def]
  simp only [grun_bind]
  rw [hf]
  simp only [Val.ty, hms]
  simp only [pure_bind]
  rw [show n + 15 = (n + 14) + 1 from rfl, boundMethod.eq_def]
  simp only [grun_bind, alloc, allocAs_run, hme, unapplyMethod, bindTParams, fieldListNames, List.map_nil,
    List.flatMap_nil, List.length_nil, bne_self_eq_false, Bool.false_eq_true, ite_false, run_pureM, List.zip_nil_left]
  have hTy := evalType_declMain hT.pkg hT.decl (n + 11) { pkg := "main", file := fiU, tenv := [] } rfl
    (by simp [Env.lookup]) rfl
  have hR := evalType_unapplyRes h hmU (env := { pkg := "main", file := fiU, tenv := [] })
    ⟨rfl, rfl, rfl, fun _ _ => by simp [Env.lookup]⟩ (n + 5) fl hd.shape
  rw [show n + 14 = (n + 13) + 1 from rfl]
  unfold evalType
  simp only [unapplySig, fieldTypes, List.flatMap_cons, List.flatMap_nil, List.isEmpty_nil, List.isEmpty_cons,
    ite_true, ite_false, Bool.false_eq_true, List.map_cons, List.map_nil, List.append_nil, List.mapM_cons,
    List.mapM_nil, grun_bind, run_pureM, hTy, hR]
  rfl


/-- **`C{}.Unapply(las)`** in `main`: the receiver saved in a new cell, then the arguments,
    then the method value called on them. -/
theorem evalExpr_unapplyCall {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {T C : String} {fl : List (String × BKind)}
    (hd : UnapplyDeclOK cx pm T C fl) {fi : Nat} {cs : Cases} (hT : SealedOK cx pm fi T cs)
    (n : Nat) (env : Env) (hp : env.pkg = "main") (hl : env.lookup C = none) (ht : env.tenv = [])
    (las : List Expr) (g : St) :
    (evalExpr cx (n + 20) env (.call (unapplyCallee C) las false)).run.run g =
      (do let vs ← evalArgs cx (n + 18) env las
          Val.single (← callValue cx (n + 18) (unapplyFn T C (unapplyResTy fl) g.cells.size) vs false)).run.run
        { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) } := by
  obtain ⟨fiC, hC⟩ := hd.ty
  have hty : (typeOf? cx (n + 18) env (unapplyCallee C)).run.run g = (.ok none, g) := by
    unfold typeOf?; rfl
  have hdf : (declaredFunc? cx (n + 18) env (unapplyCallee C)).run.run g = (.ok none, g) := by
    unfold declaredFunc?; rfl
  rw [show n + 20 = (n + 19) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [grun_bind, evalCall.eq_2]
  simp only [grun_bind, hty]
  simp only [unapplyCallee]
  simp only [unapplyCallee] at hdf
  rw [grun_bind, hdf]
  simp only [grun_bind]
  rw [show n + 18 = (n + 17) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [show n + 17 = (n + 16) + 1 from rfl, selector.eq_def]
  simp only [grun_bind]
  rw [operand_value cx (n + 15) env _ (.inr ⟨_, _, rfl⟩) g, grun_bind,
    show n + 15 = (n + 6) + 9 from rfl, evalExpr_caseLit h.toStdOK hC (n + 6) env hp hl ht g]
  simp only [run_pureM]
  rw [selectOn_unapply h hd hT n g]
  simp only []
  generalize StateT.run (ExceptT.run (evalArgs cx (n + 16 + 1 + 1) env las)) _ = r1
  rcases r1 with ⟨_ | vs, g'⟩ <;> rfl

/-- **The method value `C{}.Unapply` called**, its receiver `C{}` in its cell: `Unapply` runs. -/
theorem callValue_unapply {cx : Ctx} {pm : PkgCtx} {T C : String} {fl : List (String × BKind)}
    (hd : UnapplyDeclOK cx pm T C fl) (n : Nat) (rt : Ty) (cell : Nat) (vs : List Val) (g : St)
    (hcell : g.cells[cell]? = some (.struct_ (.named "main" C []) [])) :
    ∃ fiU, MainOK cx pm fiU ∧ (callValue cx (n + 2) (unapplyFn T C rt cell) vs false).run.run g =
      (callBody cx n (uSigEnv fiU) (unapplySig T fl) (some (unapplyBody T C fl))
        (some ("_", .struct_ (.named "main" C []) [])) vs false).run.run g := by
  obtain ⟨fiU, hmU, hme⟩ := hd.method
  refine ⟨fiU, hmU, ?_⟩
  rw [callValue.eq_def]
  simp only [unapplyFn, hme, grun_bind, loadCell, gget_run, hcell, run_pureM]
  rw [callMethod.eq_def]
  simp [unapplyMethod, uSigEnv]


/-! ## `unapply_correct` -/

/-- What galaspec's extractor `C(..)` branches on (`matchPat`, `.extract`): the value's fields
    when it is of case `C`, else nothing. -/
def caseMatch (C : String) : Spec.Val → Option (List Spec.Val)
  | .sealed _ C' fs => if C' = C then some fs else none
  | _ => none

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

theorem gframe_setDefers {A B : St} (h : GFrame A B) (d : List (List (Val × List Val × Bool))) :
    GFrame { A with defers := d } { B with defers := d } := by
  obtain ⟨h1, h2, h3, h4, h5, h6⟩ := h
  refine ⟨h1, h2, h3, h4, h5, ?_⟩
  cases A; cases B
  simp only [St.mk.injEq] at h6 ⊢
  simp_all

/-- A body's run from `uBodySt` that keeps a `GFrame`, its deferred calls restored: a
    `GFrame` of the state before the call. -/
theorem gframe_uBody {g1 g2 : St} {k : Nat} (hk : k ≤ g1.steps) (r w : Val) (T : String)
    (h : GFrame (uBodySt g1 k r w T) g2) : GFrame g1 { g2 with defers := g1.defers } := by
  have h0 : GFrame g1 { uBodySt g1 k r w T with defers := g1.defers } :=
    gframe_trans (gframe_push g1 r r.ty) (gframe_trans (gframe_push _ w _) (gframe_refl' _ k hk))
  exact gframe_trans h0 (gframe_setDefers h g1.defers)

/-- **`unapply_correct`: `C{}.Unapply(e)` in GoCore**, `e` (evaluated after the receiver is
    saved) giving the Go value `w` of a galaspec value `sv` of sealed type `T` (`KV`): the
    result is `unapplyVal fl (caseMatch C sv)`: whether `sv` is of case `C` for a case of no
    field, else `Some` of its field (or of the pair of its two fields) when it is and `None`
    when it is not; it takes exactly `unapplyU` steps beyond `e`'s, and keeps a `GFrame`. -/
theorem unapply_correct {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    {fl : List (String × BKind)} (hu : UnapplyOK cx pm T C cs tag fl)
    (n : Nat) (env : Env) (hp : env.pkg = "main") (hl : env.lookup C = none) (htenv : env.tenv = [])
    (e : Expr) (sv : Spec.Val) (w : Val) (hkv : KV (.sealed_ T cs) sv w) (g g1 : St)
    (he : (evalExpr cx (n + 67) env e).run.run
      { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) } =
        (.ok w, g1))
    (hf : GFrame { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) } g1)
    (j : Nat) (hj : g1.steps = j + unapplyU fl (caseMatch C sv).isSome) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee C) [e] false)).run.run g =
      (.ok (unapplyVal fl (caseMatch C sv)), g') ∧ GFrame g g' ∧ g'.steps = j := by
  -- The value: of a case `C'` of `T`, with tag `t'`, fields `fl'` and values `fs`.
  obtain ⟨T', C', fs, rfl⟩ : ∃ T' C' fs, sv = .sealed T' C' fs := by
    cases sv <;> cases w <;> simp_all [KV]
  obtain ⟨ws, rfl⟩ : ∃ ws, w = .struct_ (.named "main" T []) ws := by
    cases w <;> simp_all [KV]
  obtain ⟨-, -, t', fl', hlk', hbv', rfl⟩ := hkv
  let r : Val := .struct_ (.named "main" C []) []
  let gC : St := { g with cells := g.cells.push r, types := g.types.push (.named "main" C []) }
  have hfC : GFrame g gC := gframe_push g r _
  have hcell : g1.cells[g.cells.size]? = some r := pre_get hf.1 (by simp [r])
  rw [show n + 70 = (n + 50) + 20 from rfl,
    evalExpr_unapplyCall h hu.toUnapplyDeclOK hT (n + 50) env hp hl htenv [e] g]
  rw [grun_bind, show n + 50 + 18 = (n + 67) + 1 from rfl,
    evalArgs_one cx (n + 67) env e _ g1 _ he rfl]
  simp only []
  obtain ⟨fiU, hmU, hcv⟩ := callValue_unapply hu.toUnapplyDeclOK (n + 66) (unapplyResTy fl) g.cells.size
    [.struct_ (.named "main" T []) (sealedWs cs fl' fs t')] g1 hcell
  rw [show n + 66 + 2 = n + 67 + 1 from rfl] at hcv
  -- The body's environment.
  have hU : UEnv ((uSigEnv fiU).push.bind "v" (g1.cells.size + 1)) fiU (g1.cells.size + 1) := by
    have hv : ("v" : String) ≠ "_" := by decide
    refine ⟨(env_bind_parts _ _ _).1, rfl, (env_bind_parts _ _ _).2, rfl, ?_, fun x hx => ?_⟩
    · rw [Env.lookup_bind _ _ _ _ hv]; simp
    · rw [Env.lookup_bind _ _ _ _ hv, Env.lookup_push]; simp [hx, uSigEnv, Env.lookup]
  have hRes : ∀ g', (evalType cx (n + 56 + 9) (uSigEnv fiU) (unapplyResE fl)).run.run g' = (.ok (unapplyResTy fl), g') :=
    fun g' => evalType_unapplyRes h hmU (menv_uSig fiU) (n + 57) fl hu.shape g'
  -- The case test: `t' = tag` exactly when `C' = C`.
  have htC : (t' = tag) ↔ C' = C := by
    constructor
    · exact hu.uniq C' t' fl' hlk'
    · rintro rfl; rw [hu.look] at hlk'; cases hlk'; rfl
  have hcm : caseMatch C (.sealed T' C' fs) = if C' = C then some fs else none := rfl
  let wv : Val := .struct_ (.named "main" T []) (sealedWs cs fl' fs t')
  have hcw : ∀ k, (uBodySt g1 k r wv T).cells[g1.cells.size + 1]? = some wv := fun k => by
    simp [uBodySt, Array.getElem_push]
  rcases hu.shape with rfl | hfl
  · -- No field: `return v._variant == _T_C`.
    have hb := unapplyBody_nullary h.toStdOK hT hnd hu.toTagOK hU (n + 48) fl' fs t' (uBodySt g1 j r wv T) (hcw j)
    have hcb := callBody_unapply hT (n + 56) fiU [] _ r (sealedWs cs fl' fs t') g1 j
      (by simpa [unapplyU] using hj) .bool _ _ _ (by simpa [unapplyResTy] using hRes) hb (by simp [uBodySt])
      (fun g' => convert_ubool cx (n + 63) _ g')
    have hval : ((t' : Int) == (tag : Int)) = (caseMatch C (.sealed T' C' fs)).isSome := by
      rw [hcm]
      by_cases hc : C' = C
      · simp [hc, htC.mpr hc]
      · have : (t' : Int) ≠ tag := fun e => hc (htC.mp (by exact_mod_cast e))
        simp [hc, this]
    rw [hcb, hval] at hcv
    exact ⟨_, bind_single_ok _ _ _ _ hcv, gframe_trans hfC (gframe_trans hf (gframe_uBody (by simp [unapplyU] at hj; omega) r wv T (gframe_refl _))), rfl⟩
  · have hne : fl.isEmpty = false := by rcases hfl with h | h <;> cases fl <;> simp_all
    have hrt : unapplyResTy fl = optTy (payloadTy fl) := by simp [unapplyResTy, hne]
    rw [hrt] at hRes
    by_cases hc : C' = C
    · -- `v` is of case `C`: `Some` of its payload.
      subst hc
      rw [hu.look] at hlk'
      cases hlk'
      have hU1 : unapplyU fl (caseMatch C' (.sealed T' C' fs)).isSome = payloadSteps fl + 2 + 1 := by
        rcases hfl with h1 | h1 <;> simp [unapplyU, caseMatch, hne, payloadSteps, h1]
      rw [hU1] at hj
      obtain ⟨g2, hb, hf2, hs2⟩ := unapplyBody_hit h hT hnd hu.toTagOK hmU hU (n + 25) fl hfl fs
        ⟨hu.pnodup, hu.agree, hbv'⟩ (uBodySt g1 (j + payloadSteps fl + 2) r wv T) (hcw _) j (by simp [uBodySt])
      have hcb := callBody_unapply hT (n + 56) fiU fl _ r (sealedWs cs fl fs tag) g1 (j + payloadSteps fl + 2)
        (by omega) _ _ _ g2 hRes hb (by rw [gframe_defers hf2]; simp [uBodySt])
        (fun g' => convert_same cx (n + 64) (optV (payloadTy fl) (payloadV fl fs) 1) g' rfl)
      rw [hcb] at hcv
      have hv : unapplyVal fl (caseMatch C' (.sealed T' C' fs)) = optV (payloadTy fl) (payloadV fl fs) 1 := by
        simp [unapplyVal, caseMatch, hne]
      rw [hv]
      refine ⟨_, bind_single_ok _ _ _ _ hcv, gframe_trans hfC (gframe_trans hf (gframe_uBody (by omega) r wv T hf2)), hs2⟩
    · -- `v` is of another case: `None`.
      have hne' : (t' : Int) ≠ tag := fun e => hc (htC.mp (by exact_mod_cast e))
      have hU1 : unapplyU fl (caseMatch C (.sealed T' C' fs)).isSome = 2 := by
        simp [unapplyU, caseMatch, hne, hc]
      rw [hU1] at hj
      obtain ⟨g2, hb, hf2, hs2⟩ := unapplyBody_miss h hT hnd hu.toTagOK hmU hU (n + 25) fl hfl fl' fs t' hne'
        (uBodySt g1 (j + 1) r wv T) (hcw _) j (by simp [uBodySt])
      have hcb := callBody_unapply hT (n + 56) fiU fl _ r (sealedWs cs fl' fs t') g1 (j + 1)
        (by omega) _ _ _ g2 hRes hb (by rw [gframe_defers hf2]; simp [uBodySt])
        (fun g' => convert_same cx (n + 64) (optV (payloadTy fl) (payloadZ fl) 0) g' rfl)
      rw [hcb] at hcv
      have hv : unapplyVal fl (caseMatch C (.sealed T' C' fs)) = optV (payloadTy fl) (payloadZ fl) 0 := by
        simp [unapplyVal, caseMatch, hne, hc]
      rw [hv]
      refine ⟨_, bind_single_ok _ _ _ _ hcv, gframe_trans hfC (gframe_trans hf (gframe_uBody (by omega) r wv T hf2)), hs2⟩


/-- **`unapply_correct` on a local**: `C{}.Unapply(x)`, `x` a local holding the Go value of
    a galaspec value of sealed type `T`. -/
theorem unapply_local {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    {fl : List (String × BKind)} (hu : UnapplyOK cx pm T C cs tag fl)
    (n : Nat) (env : Env) (hp : env.pkg = "main") (hl : env.lookup C = none) (htenv : env.tenv = [])
    (x : String) (cell : Nat) (hx : env.lookup x = some cell) (hxn : x ≠ "_")
    (sv : Spec.Val) (w : Val) (hkv : KV (.sealed_ T cs) sv w) (g : St) (hc : g.cells[cell]? = some w)
    (j : Nat) (hj : g.steps = j + unapplyU fl (caseMatch C sv).isSome) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee C) [.ident x] false)).run.run g =
      (.ok (unapplyVal fl (caseMatch C sv)), g') ∧ GFrame g g' ∧ g'.steps = j := by
  have hnp : ∀ what, w ≠ .poison what := by
    intro what he; subst he; cases sv <;> simp [KV] at hkv
  let gC : St := { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) }
  have hcC : gC.cells[cell]? = some w := pre_get (gframe_push g _ _).1 hc
  exact unapply_correct h hT hnd hu n env hp hl htenv (.ident x) sv w hkv g gC
    (evalExpr_local cx (n + 66) env x cell w gC hx hcC hnp hxn) (gframe_refl _) j hj

end Gala.M5
