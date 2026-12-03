/-
  # M5, step 4a: GoCore's runs of the standard library code a struct's lowering reaches

  `std.NewImmutable(x)` and `x.Get()` of an `Immutable[T]`, as `stdExcerpt` declares them,
  run in GoCore for whole programs.
-/
import Gala.M5.Expr
import Gala.M5.StdExcerpt

namespace Gala.M5
open Gala.GoCore.Full

/-- **Type inference for `NewImmutable(w)`**, `w` typed: `T` is `w`'s type. -/
theorem inferTArgs_newImm_typed (defs : TypeDefs) (noCore : Expr → Bool) (w : Val)
    (hw : w.ty.isUntyped = false) (g : St) :
    (inferTArgs defs noCore immTps newImmSig [] [w] false).run.run g = (.ok [w.ty], g) := by
  have hu : unify ["T"] defs maxUnifyDepth (.ident "T") w.ty = [("T", w.ty)] := by
    rw [show maxUnifyDepth = 63 + 1 from rfl, unify.eq_def]; simp
  dsimp only [inferTArgs, immTps, newImmSig, fieldListNames, fieldTypes]
  simp only [List.isEmpty_cons, Bool.false_eq_true, ite_false, List.map_cons, List.map_nil,
    List.zip_cons_cons, List.zip_nil_right, List.filter_cons, hw, Bool.not_false, ite_true,
    List.filter_nil, List.flatMap_cons, List.flatMap_nil, List.append_nil, hu, List.getElem?_nil]
  simp [List.zipIdx, solved?, List.mapM_cons]
  rfl

/-- **Type inference for `NewImmutable(c)`**, `c` an untyped constant of kind `k` other than
    `nil` (a literal argument): `T` is the constant's default type, as Go gives it (`any` has
    no core type and no constraint mentions `T`). -/
theorem inferTArgs_newImm_untyped (defs : TypeDefs) (noCore : Expr → Bool)
    (hnc : noCore (.ident "any") = true) (w : Val) (k : UKind) (hw : w.ty = .untyped k)
    (t : Ty) (hk : k.default = some t) (hr : k ≠ .rune) (hf : k ≠ .float) (g : St) :
    (inferTArgs defs noCore immTps newImmSig [] [w] false).run.run g = (.ok [t], g) := by
  have hkn : k ≠ .nil := by rintro rfl; simp [UKind.default] at hk
  have hkn2 : (k != UKind.nil) = true := by cases k <;> first | rfl | exact absurd rfl hkn
  have hf2 : (UKind.float == k) = false := by cases k <;> first | rfl | exact absurd rfl hf
  have hr2 : (UKind.rune == k) = false := by cases k <;> first | rfl | exact absurd rfl hr
  have hmm : mayMention "T" maxUnifyDepth (.ident "any") = false := by
    rw [show maxUnifyDepth = 63 + 1 from rfl, mayMention.eq_def]; simp
  dsimp only [inferTArgs, immTps, newImmSig, fieldListNames, fieldTypes]
  simp [List.zipIdx, solved?, List.mapM_cons, hnc, hmm, hk, hw, hkn2, hf2, hr2,
    Ty.isUntyped]
  rfl


/-- `Get` as GoCore's method table holds it. -/
def getMethod : Method := { file := 0, recvName := "i", ptr := false, recvTParams := ["T"], sig := getSig, body := some getBody }

/-- **The standard library of `cx` is `stdExcerpt`'s part** the lowered code reaches:
    `Immutable`, `NewImmutable` and `Immutable.Get`, declared as there, in a file of no
    imports. -/
structure StdOK (cx : Ctx) (p : PkgCtx) : Prop where
  pkg : cx.pkgs.get? stdPath = some p
  imm : p.objs.get? "Immutable" = some (.type 0 immSpec)
  newImm : p.objs.get? "NewImmutable" = some (.func 0 immTps newImmSig (some newImmBody))
  get : p.methods.get? "Immutable.Get" = some getMethod
  imports : p.imports[0]? = some []

/-- The environment of `std`'s file with `T` bound to `t`. -/
def immEnv (t : Ty) : Env := { pkg := stdPath, file := 0, tenv := [("T", t)] }

theorem evalType_T (cx : Ctx) (n : Nat) (t : Ty) (targs : List Ty) (g : St) :
    (evalType cx (n + 2) { pkg := stdPath, file := 0, tenv := [("T", t)], targs } (.ident "T")).run.run g =
      (.ok t, g) := by
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [Env.lookup]
  rfl
/-- `struct { value T }` with `T` bound to `t`. -/
theorem evalType_immStruct (cx : Ctx) (n : Nat) (t : Ty) (g : St) :
    (evalType cx (n + 3) { pkg := stdPath, file := 0, tenv := [("T", t)] }
      (.structType [.mk ["value"] (.ident "T")])).run.run g = (.ok (.struct_ [("value", t)]), g) := by
  rw [evalType.eq_2]
  simp only [fieldTypes, List.flatMap_cons, List.flatMap_nil, List.map_cons, List.map_nil,
    List.append_nil, List.mapM_cons, List.mapM_nil, grun_bind, evalType_T, ExceptT.run_pure, StateT.run_pure]
  simp [fieldNames]
  rfl

/-- **`Immutable[t]`'s underlying type** is `struct { value t }`. -/
theorem underlying_imm {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (g : St) :
    (underlying cx (n + 4) (immTy t)).run.run g = (.ok (.struct_ [("value", t)]), g) := by
  have h1 := h.pkg; have h2 := h.imm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hc : cx.pkgs.contains stdPath = true := by
    simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  simp only [immTy]
  rw [underlying.eq_2]
  have hloc : isLocalTypeName "Immutable" = false := by
    have hs : "Immutable".contains '·' = false := by simp [String.contains]
    unfold isLocalTypeName localTypeSep; exact hs
  simp [hloc, hc, pkgCtx, h1, h2, immSpec, bindTParams, immTps, fieldListNames]
  simp only [grun_bind, evalType_immStruct]
  rw [show n + 3 = (n + 2) + 1 from rfl, underlying.eq_def]
  rfl
end Gala.M5
