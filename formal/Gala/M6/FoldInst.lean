/-
  # M6 step 3: the folding on pinned instances

  * `cval` on the cases where exact integers and Go most often part ways, each against the
    value Go gives the untyped constant expression: `^` of a negative (`-x - 1`), `>>` of a
    negative (arithmetic), `/` and `%` with a negative operand (truncated toward zero), and
    `(1 << 70) >> 68`; `none` for a division by zero, a negative or too large shift count,
    and an intermediate value past the precision bound.
  * The side condition: `-2^63` folds, `2^63` does not (`foldable`).
  * `sum_fold`: the folding changes a body (`var sum = 16 + 1` becomes `var sum = 17`), so
    `execStmts_fold_lit` and `execStmts_fold_tree` relate two different bodies there.
  * `fact_validatesFold`: `tco_factorial`'s pinned text validates with folding at `K = 11`,
    so `validateFold_correct` applies to it.
  * `checkFold` validates the program of `sum_fold` and rejects its variants whose value
    does not fit `int` or that divide by zero, by the first difference.
-/
import Gala.M6.FoldValidate
import Gala.M6.ValidateInst

namespace Gala.M6

open Gala Gala.GoCore.Full Gala.M5

/-- `-x`, as the transpiler writes a negative constant. -/
def neg (x : Expr) : Expr := .unary "-" x

theorem cval_bitNot_neg : cval (.unary "^" (neg (.intLit 5))) = some 4 := by decide +kernel
theorem cval_shr_neg : cval (.binary ">>" (neg (.intLit 7)) (.intLit 1)) = some (-4) := by decide +kernel
theorem cval_div_neg : cval (.binary "/" (neg (.intLit 7)) (.intLit 2)) = some (-3) := by decide +kernel
theorem cval_mod_neg : cval (.binary "%" (neg (.intLit 7)) (.intLit 2)) = some (-1) := by decide +kernel
theorem cval_div_negR : cval (.binary "/" (.intLit 7) (neg (.intLit 2))) = some (-3) := by decide +kernel
theorem cval_mod_negR : cval (.binary "%" (.intLit 7) (neg (.intLit 2))) = some 1 := by decide +kernel
theorem cval_shift_big : cval (.binary ">>" (.paren (.binary "<<" (.intLit 1) (.intLit 70))) (.intLit 68)) = some 4 := by
  decide +kernel
theorem cval_div_zero : cval (.binary "/" (.intLit 1) (.intLit 0)) = none := by decide +kernel
theorem cval_shift_negCount : cval (.binary "<<" (.intLit 1) (neg (.intLit 1))) = none := by decide +kernel
theorem cval_shift_bigCount : cval (.binary "<<" (.intLit 0) (.intLit 513)) = none := by decide +kernel
theorem cval_past_bound : cval (.binary ">>" (.binary "<<" (.intLit 1) (.intLit 512)) (.intLit 511)) = none := by decide +kernel

/-- `2^63`, just past `int`, is not folded; `-2^63` is. -/
theorem foldable_2p63 : foldable (.binary "<<" (.intLit 1) (.intLit 63)) = false := by decide +kernel
theorem foldable_neg2p63 : foldable (neg (.binary "<<" (.intLit 1) (.intLit 63))) = true := by decide +kernel
theorem foldV_neg2p63 : foldV (neg (.binary "<<" (.intLit 1) (.intLit 63))) = neg (.intLit 9223372036854775808) :=
  eqE_sound _ _ (by decide +kernel)

/-- `var sum = 0x10 + 0x01; fmt.Println(sum)`, as the transpiler writes it, and as the
    lowering does. -/
def sumCli : List Stmt :=
  [.decl (.value false [.mk ["sum"] none [.binary "+" (.intLit 16) (.intLit 1)]]), printS [.ident "sum"]]
def sumLow : List Stmt := [.decl (.value false [.mk ["sum"] none [.intLit 17]]), printS [.ident "sum"]]

/-- **The folding changes the pinned body**, by `foldDepth sumCli = 2` levels of depth. -/
theorem sum_fold : foldSs sumCli = sumLow ∧ sumCli ≠ sumLow ∧ foldDepth sumCli = 2 := by
  refine ⟨eqSs_sound _ _ (by decide +kernel), fun h => by simp [sumCli, sumLow] at h, by decide +kernel⟩

/-- **`tco_factorial`'s pinned text validates with folding** at `K = 11`. -/
theorem fact_validatesFold : validateFold 11 factProg factProgGo = true := by
  have hgc : Order.gc factProgGo = factProgGo := by
    rw [← factQ_eq]; exact lowerProgram_gc fact_lowerProgram
  have hmb : mainBody factProgGo = some factMainGo := rfl
  have hf : eqSs (foldSs factMainGo) factMainGo = true := by decide +kernel
  have hr : replaceMain factProgGo factMainGo = factProgGo := rfl
  rw [validateFold, fact_lowerProgram, factQ_eq]
  simp only [validateFoldWith, hmb, hr, hgc, hf, progEq_refl_fact, Bool.and_self]

/-- The program of `sum_fold`: galaspec's, and the transpiler's Go with `value` for
    `0x10 + 0x01`. -/
def sumMainOf (value : Spec.Expr) : Spec.Func :=
  { name := "main", params := [], defaults := [], result := none,
    body := .block [.decl .val ["sum"] false none [value], .call (.name "Println") [.name "sum"]] }
def sumProgOf (value : Spec.Expr) : Spec.Program := ⟨[⟨"examples/sum.gala", "main", [.func (sumMainOf value)]⟩]⟩
def sumGoOf (value : Expr) : Program :=
  progOf [] [] [mainEntry [.decl (.value false [.mk ["sum"] none [value]]), printS [.ident "sum"]]] true

#guard checkFold (sumProgOf (.binary "+" (.lit (.int 16)) (.lit (.int 1)))) (sumGoOf (.binary "+" (.intLit 16) (.intLit 1)))
  == ("validated K=11", 0)
-- Without folding, the same Go is rejected.
#guard (check (sumProgOf (.binary "+" (.lit (.int 16)) (.lit (.int 1))))
  (sumGoOf (.binary "+" (.intLit 16) (.intLit 1)))).2 == 1
-- `2^63` does not fit `int`: neither galaspec's nor the lowering's program is the transpiler's.
#guard (checkFold (sumProgOf (.binary "-" (.binary "<<" (.lit (.int 1)) (.lit (.int 63))) (.lit (.int 1))))
  (sumGoOf (.binary "-" (.binary "<<" (.intLit 1) (.intLit 63)) (.intLit 1)))).1 == "validated K=11"
#guard (checkFold (sumProgOf (.binary "-" (.binary "<<" (.lit (.int 1)) (.lit (.int 63))) (.lit (.int 1))))
  (sumGoOf (.binary "<<" (.intLit 1) (.intLit 63)))).1.startsWith "rejected K=11"
-- A division by zero is not folded.
#guard (checkFold (sumProgOf (.lit (.int 1))) (sumGoOf (.binary "/" (.intLit 1) (.intLit 0)))).1.startsWith
  "rejected K=11: func main differs"

end Gala.M6
