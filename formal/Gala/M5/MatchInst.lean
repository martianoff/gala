/-
  # M5 step 4c1: a tail `match`, through the lowering

  ```
  func area(s Shape) int = s match {
      case Circle(r) => 3 * r * r
      case Rect(w, h) => w * h
      case _ => 0
  }
  ```

  `area` lowers to the Go the gala CLI writes for it (`area_lowerFun`): `_subj := s`, each
  arm's prefix (`Unapply`, `IsDefined`, `Value.Get`, `_ = ..`, the binders' reads) and its
  `if`, the catch-all as the last `else`.
-/
import Gala.M5.SealedInst
import Gala.M5.MatchDiv

namespace Gala.M5

open Gala.GoCore.Full

def mul (a b : Spec.Expr) : Spec.Expr := .binary "*" a b

def areaF : Spec.Func :=
  { name := "area", params := [⟨"s", shapeT⟩], defaults := [none], result := intT,
    body := .mtch (.name "s")
      [(.extract "Circle" [.name "r"], none, mul (mul (.lit (.int 3)) (.name "r")) (.name "r")),
       (.extract "Rect" [.name "w", .name "h"], none, mul (.name "w") (.name "h")),
       (.wild, none, .lit (.int 0))] }

def areaDs : Spec.Decls := { shapeDs with funcs := shapeDs.funcs ++ [("area", areaF)] }

/-! The expected text is written out independently of the lowering's helpers. -/

def asgE (x : String) (e : Expr) : Stmt := .assign ":=" [.ident x] [e]
def mcallE (x m : String) : Expr := .call (.selector (.ident x) m) [] false
def fgetE (x F : String) : Expr := .call (.selector (.selector (.ident x) F) "Get") [] false
def unapE (C : String) : Expr := .call (.selector (.composite (some (.ident C)) []) "Unapply") [.ident "_subj"] false

/-- **`area` as the gala CLI writes it** (temporaries numbered from `_tmp_1`, as the CLI does
    for the program's first `match`). -/
def areaBody : List Stmt :=
  [.block [asgE "_subj" (.ident "s"),
    .block [asgE "_tmp_1" (unapE "Circle"),
      asgE "_tmp_2" (mcallE "_tmp_1" "IsDefined"),
      asgE "_tmp_3" (fgetE "_tmp_1" "Value"),
      .assign "=" [.ident "_"] [.ident "_tmp_3"],
      asgE "_tmp_r" (.ident "_tmp_3"),
      .if_ none (.ident "_tmp_2") [asgE "r" (.ident "_tmp_r"),
          .ret [.binary "*" (.binary "*" (.intLit 3) (.ident "r")) (.ident "r")]]
        (some (.block [
          asgE "_tmp_4" (unapE "Rect"),
          asgE "_tmp_5" (mcallE "_tmp_4" "IsDefined"),
          asgE "_tmp_6" (fgetE "_tmp_4" "Value"),
          .assign "=" [.ident "_"] [.ident "_tmp_6"],
          asgE "_tmp_w" (fgetE "_tmp_6" "V1"),
          asgE "_tmp_h" (fgetE "_tmp_6" "V2"),
          .if_ none (.ident "_tmp_5") [asgE "w" (.ident "_tmp_w"), asgE "h" (.ident "_tmp_h"),
              .ret [.binary "*" (.ident "w") (.ident "h")]]
            (some (.block [.ret [.intLit 0]]))]))]]]

/-- The program's step factor: `12` per arm of its largest `match`, and one. -/
theorem area_S : (progSigs areaDs).S = 37 := by decide

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
/-- **`area` lowers to the CLI's Go.** -/
theorem area_lowerFun : lowerFun 200 (progSigs areaDs) "area" areaF = some areaBody := rfl

-- Evaluation, not proof: `lowerProg` lowers the whole program (its fit check reads method
-- keys `buildPkg` computes with `String.splitOn`, which the kernel does not evaluate).
#guard (lowerProg 200 areaDs).isSome

/-! ## #996's scoping, through the theorems

  ```
  func pick(s Shape, r int) int = s match {
      case Rect(r, _) => r
      case Circle(side) => side + r
      case _ => 0
  }
  pick(Circle(3), 7)
  ```

  The guard-free form of #996's program (its guarded original comes with step 4c2's
  guards): the `Rect` arm misses, and its binder `r` must not hide the parameter `r` in the
  `Circle` arm. The lowering reads the binder's field into `_tmp_r` on the miss too, but
  binds `r` only inside the arm's `if`, so the `Circle` arm reads the parameter: `3 + 7 = 10`
  on both sides. A leaky lowering binding `r` before the test would read the zero pair's
  `V1`, `0`, and give `3`: #996's 3-versus-10. -/

def pick996F : Spec.Func :=
  { name := "pick", params := [⟨"s", shapeT⟩, ⟨"r", intT⟩], defaults := [none, none], result := intT,
    body := .mtch (.name "s")
      [(.extract "Rect" [.name "r", .wild], none, .name "r"),
       (.extract "Circle" [.name "side"], none, .binary "+" (.name "side") (.name "r")),
       (.wild, none, .lit (.int 0))] }

def pick996Ds : Spec.Decls := { shapeDs with funcs := shapeDs.funcs ++ [("pick", pick996F)] }

def pick996Call : Spec.Expr := .call (.name "pick") [.call (.name "Circle") [.lit (.int 3)], .lit (.int 7)]

def pick996CallG : Expr := .call (.ident "pick") [.call (applyCallee "Circle") [.intLit 3] false, .intLit 7] false

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem pick996_lowerC : lowerC 200 (progSigs pick996Ds) (fun _ => none) pick996Call = some (.int, pick996CallG) := by
  with_unfolding_all rfl

def pick996Core : Spec.Core := { locals := [], globals := [], out := "" }
def pick996Env : Env := { pkg := "main", file := 0 }

/-- The state relation at the call, in any context meeting `FunRel` for the program. -/
theorem pick996_inv3 {K : Nat} {cx : Ctx} (hF : FunRel K (progSigs pick996Ds) pick996Ds cx "main") (g : St)
    (hc : g.cells = #[]) (ht : g.types = #[]) (ho : g.out = "") :
    Inv3 cx "main" (progSigs pick996Ds) (fun _ => none) pick996Core g pick996Env := by
  obtain ⟨p, hpk, hobjs, -⟩ := hF.pkg
  refine ⟨⟨(fun _ _ h => by cases h), ho.symm, ?_⟩, rfl, rfl, fun x _ => ⟨rfl, fun _ => by simp [pick996Env, Env.lookup]⟩,
    fun _ _ => rfl, by simp [hc, ht], fun S fs h => ?_⟩
  · refine ⟨rfl, fun x hx => ?_⟩
    have ho : p.objs.get? x = none := hobjs x (by simp only [List.mem_cons] at hx ⊢; rcases hx with h | h | h <;> simp_all)
    have hexp : exported x = false := by
      simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
      rcases hx with rfl | rfl <;> decide
    exact ⟨by simp [pick996Env, Env.lookup], p, hpk, ho, nameOwner_none _ pick996Env x p hpk ho hexp⟩
  · simp [progSigs, structTable, pick996Ds, shapeDs] at h

/-- **`pick(Circle(3), 7)` in GoCore gives `10`**, where galaspec does (checked below by
    evaluation): `calls_correct`, in any context `lowerProg` builds for the program. -/
theorem pick_gocore_10 {q : Program} (hq : lowerProg 200 pick996Ds = some q) (steps d : Nat) (s' : Spec.St)
    (hspec : (Spec.eval pick996Ds d pick996Call).run.run { pick996Core with steps } = (.ok (.int 10), s'))
    (g : St) (hc : g.cells = #[]) (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs pick996Ds).S * steps ≤ g.steps)
    (N : Nat) (hN : N ≥ 200 * d) :
    ∃ g', (evalExpr (buildCtx q) N pick996Env pick996CallG).run.run g = (.ok (.int intTy 10), g') := by
  have hF := lowerProg_funRel hq
  have h := calls_correct pick996Ds (buildCtx q) "main" 200 (progSigs pick996Ds) hF (by omega) (fun _ => none) pick996Call .int
    pick996CallG pick996_lowerC { pick996Core with steps } g pick996Env (pick996_inv3 hF g hc ht ho) hg d N hN
  rw [hspec] at h
  obtain ⟨w, g', hr, hkv, hu, -⟩ := h
  refine ⟨g', ?_⟩
  rw [hr]
  obtain ⟨hv, -⟩ := (kv_base rfl).1 hkv
  cases hv with
  | int _ _ => rfl
  | intU _ _ => exact absurd trivial (hu rfl)

-- Evaluation, not proof: galaspec's run of the call gives `10`, and `lowerProg` lowers the
-- program (`pick_gocore_10`'s hypotheses).
#guard match (Spec.eval pick996Ds 20 pick996Call).run.run { pick996Core with steps := 200 } with
  | (.ok (.int 10), _) => true
  | _ => false
#guard (lowerProg 200 pick996Ds).isSome

end Gala.M5
