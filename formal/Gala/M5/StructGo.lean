/-
  # M5, step 4a: GoCore's runs of the standard library code a struct's lowering reaches

  `std.NewImmutable(x)` and `x.Get()` of an `Immutable[T]`, as `stdExcerpt` declares them,
  run in GoCore for whole programs.
-/
import Gala.M5.Expr
import Gala.M5.StdExcerpt

namespace Gala.M5
open Gala.GoCore.Full

/-- `NewImmutable`'s type parameters and signature, as `stdExcerpt` declares them. -/
def newImmTps : List Field := [.mk ["T"] (.ident "any")]
def newImmSig : Sig := .mk [.mk ["v"] (.ident "T")] [.mk [] (immE (.ident "T"))] false

/-- **Type inference for `NewImmutable(w)`**, `w` typed: `T` is `w`'s type. -/
theorem inferTArgs_newImm_typed (defs : TypeDefs) (noCore : Expr → Bool) (w : Val)
    (hw : w.ty.isUntyped = false) (g : St) :
    (inferTArgs defs noCore newImmTps newImmSig [] [w] false).run.run g = (.ok [w.ty], g) := by
  have hu : unify ["T"] defs maxUnifyDepth (.ident "T") w.ty = [("T", w.ty)] := by
    rw [show maxUnifyDepth = 63 + 1 from rfl, unify.eq_def]; simp
  dsimp only [inferTArgs, newImmTps, newImmSig, fieldListNames, fieldTypes]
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
    (inferTArgs defs noCore newImmTps newImmSig [] [w] false).run.run g = (.ok [t], g) := by
  have hkn : k ≠ .nil := by rintro rfl; simp [UKind.default] at hk
  have hkn2 : (k != UKind.nil) = true := by cases k <;> first | rfl | exact absurd rfl hkn
  have hf2 : (UKind.float == k) = false := by cases k <;> first | rfl | exact absurd rfl hf
  have hr2 : (UKind.rune == k) = false := by cases k <;> first | rfl | exact absurd rfl hr
  have hmm : mayMention "T" maxUnifyDepth (.ident "any") = false := by
    rw [show maxUnifyDepth = 63 + 1 from rfl, mayMention.eq_def]; simp
  dsimp only [inferTArgs, newImmTps, newImmSig, fieldListNames, fieldTypes]
  simp [List.zipIdx, solved?, List.mapM_cons, hnc, hmm, hk, hw, hkn2, hf2, hr2,
    Ty.isUntyped]
  rfl

end Gala.M5
