/-
  # M5 step 4b: sealed values, through the lowering

  ```
  sealed type Shape {
      case Circle(R int)
      case Rect(W int, H int)
      case Empty()
  }
  func mkCircle(r int) Shape = Circle(r)
  func circW(s Shape) int = s.W
  ```

  The sealed table reads `Shape`'s cases with the transformer's tags (`shape_table`); the
  program's step factor is `2` (`shape_S`). `mkCircle` lowers to the Go the gala CLI writes for
  it, `return Circle{}.Apply(r)` (`mkCircle_lowerFun`), and `circW` to `return s.W.Get()`
  (`circW_lowerFun`). `Shape`'s declarations are the CLI's text (`shape_decls`): the struct of
  its slots and `_variant`, the tag constants, and each case's type and `Apply` (its
  `Unapply` and generated methods are left out: no lowered function reaches them). A read of
  a slot the value's case lacks gives the zero value on both sides (`circW_zero`): galaspec's
  `getField` and the slot GoCore's `Circle` value holds.
-/
import Gala.M5.StructInst

namespace Gala.M5

open Gala.GoCore.Full

def shapeT : Option Spec.Ty := some (.name "Shape")

def mkCircleF : Spec.Func :=
  { name := "mkCircle", params := [⟨"r", intT⟩], defaults := [none], result := shapeT,
    body := .call (.name "Circle") [.name "r"] }

def circWF : Spec.Func :=
  { name := "circW", params := [⟨"s", shapeT⟩], defaults := [none], result := intT, body := .select (.name "s") "W" }

def shapeDs : Spec.Decls :=
  { funcs := [("mkCircle", mkCircleF), ("circW", circWF)], structs := [], shorthands := [],
    sealeds := [("Shape", [⟨"Circle", false, [{ name := "R", type := intT, mutable := false }]⟩,
      ⟨"Rect", false, [{ name := "W", type := intT, mutable := false }, { name := "H", type := intT, mutable := false }]⟩,
      ⟨"Empty", false, []⟩])],
    unsupported := [] }

def shapeCases : Cases := [("Circle", 1, [("R", .int)]), ("Rect", 2, [("W", .int), ("H", .int)]), ("Empty", 3, [])]

/-- The sealed table: `Shape`'s cases, tagged `1`, `2`, `3` as the transformer tags them. -/
theorem shape_table : sealedTable shapeDs "Shape" = some shapeCases := by decide

/-- **The program's step factor is `2`**: it has a sealed type of the table. -/
theorem shape_S : (progSigs shapeDs).S = 2 := by decide

/-- `return Circle{}.Apply(r)` -/
def mkCircleBody : List Stmt := [.ret [.call (applyCallee "Circle") [.ident "r"] false]]

/-- `return s.W.Get()` -/
def circWBody : List Stmt := [.ret [.call (.selector (.selector (.ident "s") "W") "Get") [] false]]

theorem mkCircle_lowerFun : lowerFun 24 (progSigs shapeDs) "mkCircle" mkCircleF = some mkCircleBody := rfl

theorem circW_lowerFun : lowerFun 24 (progSigs shapeDs) "circW" circWF = some circWBody := rfl

/-- `std.Immutable[int]` -/
def immIntE : Expr := immSelE (.ident "int")

/-- An `Apply` as the CLI writes it: `func (_ C) Apply(ps) Shape { return Shape{els} }`. -/
def shapeApply (C : String) (ps : List Field) (els : List Expr) : Decl :=
  .func "Apply" (some (.mk ["_"] (.ident C))) [] (.mk ps [.mk [] (.ident "Shape")] false)
    (some [.ret [.composite (some (.ident "Shape")) els]])

/-- **`Shape`'s declarations, as the gala CLI writes them** (`Unapply` and the generated
    methods left out). -/
theorem shape_decls : sealedDecls ("Shape", shapeCases) =
    [.type [.mk "Shape" [] false (.structType [.mk ["R"] immIntE, .mk ["W"] immIntE, .mk ["H"] immIntE,
        .mk ["_variant"] (.ident "uint8")])],
     .value true [.mk ["_Shape_Circle"] (some (.ident "uint8")) [.intLit 1],
       .mk ["_Shape_Rect"] (some (.ident "uint8")) [.intLit 2],
       .mk ["_Shape_Empty"] (some (.ident "uint8")) [.intLit 3]],
     .type [.mk "Circle" [] false (.structType [])],
     shapeApply "Circle" [.mk ["R"] (.ident "int")]
       [.keyValue (.ident "R") (.call newImmSel [.ident "R"] false), .keyValue (.ident "_variant") (.ident "_Shape_Circle")],
     .type [.mk "Rect" [] false (.structType [])],
     shapeApply "Rect" [.mk ["W"] (.ident "int"), .mk ["H"] (.ident "int")]
       [.keyValue (.ident "W") (.call newImmSel [.ident "W"] false), .keyValue (.ident "H") (.call newImmSel [.ident "H"] false),
        .keyValue (.ident "_variant") (.ident "_Shape_Rect")],
     .type [.mk "Empty" [] false (.structType [])],
     shapeApply "Empty" [] [.keyValue (.ident "_variant") (.ident "_Shape_Empty")]] := rfl

/-- **A read of a slot the case lacks gives zero on both sides**: `Circle(5).W` is galaspec's
    `0`, and GoCore's `Circle(5)` holds `Immutable[int]{0}` in `W`'s slot, `KV`-related. -/
theorem circW_zero (c : Spec.Core) :
    (Spec.getField shapeDs (.sealed "Shape" "Circle" [.int 5]) "W").run.run c = (.ok (.int 0), c) ∧
      sealedWs shapeCases [("R", .int)] [.int 5] 1 =
        [.struct_ (immTy intTy) [.int intTy 5], .struct_ (immTy intTy) [.int intTy 0],
         .struct_ (immTy intTy) [.int intTy 0], .int (.int .uint8) 1] ∧
      KV .int (.int 0) (.int intTy 0) := by
  refine ⟨rfl, rfl, ⟨.int 0 (by decide), rfl⟩⟩

end Gala.M5
