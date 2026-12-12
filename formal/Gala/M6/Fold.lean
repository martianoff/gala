/-
  # M6 step 3: constant expressions in `main`'s declarations

  The transpiler writes a source constant expression as it is (`var sum = 0x10 + 0x01`);
  galaspec folds it before a run (`Gala/Const.lean`) and the reference lowering writes the
  value (`var sum = 17`). Go evaluates such an expression exactly, as an untyped constant
  (Go spec, "Constant expressions"), and so does GoCore. This file relates the two forms.

  * `cval` is the exact value of a constant integer tree (integer literals, parentheses,
    the unary `- + ^` and the binary integer operators) as GoCore computes it: over `Int`,
    never wrapped, `none` where GoCore stops (a division by zero, a negative shift count)
    and where an intermediate value or a shift count is past `cBits` bits, which gc
    certainly accepts (it keeps at least 512 bits of precision for integer constants), so
    that no folded tree is one gc refuses for its size.
  * `foldSs` replaces, in `main`'s top-level statements only, each value of an untyped
    `var names = values` declaration whose values are all such trees by the literal the
    lowering writes for it (`litOf`, `lowerLit`'s form). **Side condition**: each folded
    value fits `int`, the type the declaration gives an untyped integer constant (GoCore's
    `int` is 64 bits, as gc's is on the platforms the differential run uses). It is checked
    per value (`foldable`); GoCore's `defaultVal` does not check it, and the transpiler's
    Go having compiled is not taken as evidence of it.
  * `evalExpr_ctree`: GoCore evaluates a tree to its untyped value, with no effect, at every
    depth from its height on, and runs out of fuel below it.
  * `execStmts_fold_lit` and `execStmts_fold_tree`: in any context, the folded body and the
    transpiler's body run alike: where the folded one does not run out of fuel, the
    transpiler's does the same with `D` more depth (`foldDepth`), and where the
    transpiler's does not, the folded one does the same at the same depth.
-/
import Gala.M5.GoFuel
import Gala.M5.Stmt
import Gala.M5.DivBase

namespace Gala.M6

open Gala Gala.GoCore.Full Gala.M5

/-! ## Constant integer trees -/

/-- The precision bound: a folded intermediate value has fewer than `cBits` bits of
    magnitude, a shift count is at most `cBits`. -/
def cBits : Nat := 512

/-- A value within the precision bound. -/
def cOK (v : Int) : Option Int := if v.natAbs < 2 ^ cBits then some v else none

/-- A unary operator on an untyped integer constant, as GoCore's `unary`. -/
def cUnary (op : String) (x : Int) : Option Int :=
  if op == "-" then some (-x) else if op == "+" then some x else if op == "^" then some (bitNot x) else none

/-- A binary operator on untyped integer constants, as GoCore's `binary`, `intOp` and
    `shiftOp` compute it: exact, a quotient truncated toward zero, `>>` arithmetic. -/
def cBinary (op : String) (x y : Int) : Option Int :=
  if op == "<<" || op == ">>" then
    if y < 0 || (cBits : Int) < y then none
    else if op == "<<" then some (x * 2 ^ y.toNat) else some (shiftR x y.toNat)
  else if (op == "/" || op == "%") && y == 0 then none
  else if op == "+" then some (x + y) else if op == "-" then some (x - y)
  else if op == "*" then some (x * y) else if op == "/" then some (x.tdiv y)
  else if op == "%" then some (x.tmod y) else if op == "&" then some (bitAnd x y)
  else if op == "|" then some (bitOr x y) else if op == "^" then some (bitXor x y)
  else if op == "&^" then some (bitAnd x (bitNot y)) else none

/-- The exact value of a constant integer tree, `none` for any other expression. -/
def cval : Expr → Option Int
  | .intLit v => cOK v
  | .paren e => cval e
  | .unary op e => (cval e).bind fun x => (cUnary op x).bind cOK
  | .binary op l r => (cval l).bind fun x => (cval r).bind fun y => (cBinary op x y).bind cOK
  | _ => none

/-- The depth GoCore needs to evaluate a tree. -/
def height : Expr → Nat
  | .paren e => height e + 1
  | .unary _ e => height e + 1
  | .binary _ l r => max (height l) (height r) + 1
  | _ => 1

/-- The literal the lowering writes for an integer (`lowerLit`): `-` of the magnitude for a
    negative one, as Go has no negative literals. -/
def litOf (v : Int) : Expr := if v < 0 then .unary "-" (.intLit (-v)) else .intLit v

/-- Whether `e` is folded: a tree whose value fits `int` (the side condition) and whose
    literal is no deeper than it. -/
def foldable (e : Expr) : Bool :=
  match cval e with
  | some v => IntKind.int.represents v && decide (height (litOf v) ≤ height e)
  | none => false

/-- A folded value: its literal. -/
def foldV (e : Expr) : Expr :=
  match cval e with
  | some v => litOf v
  | none => e

/-- A top-level statement of `main`, folded: an untyped `var` declaration of one spec whose
    values are all foldable gets their literals; every other statement is kept. -/
def foldS : Stmt → Stmt
  | s@(.decl (.value false [.mk names none vals])) =>
    if !vals.isEmpty && vals.all foldable then .decl (.value false [.mk names none (vals.map foldV)]) else s
  | s => s

/-- `main`'s body, folded. -/
def foldSs (ss : List Stmt) : List Stmt := ss.map foldS

/-- The greatest height in `es`, 0 if empty. -/
def hmax (es : List Expr) : Nat := es.foldr (fun e m => max (height e) m) 0

/-- The depth a statement's trees need beyond their literals. -/
def foldD : Stmt → Nat
  | .decl (.value false [.mk _ none vals]) => hmax vals
  | _ => 0

/-- The extra depth `main`'s body needs over its folded form. -/
def foldDepth (ss : List Stmt) : Nat := ss.foldr (fun s m => max (foldD s) m) 0

/-! ## GoCore's evaluation of a tree -/

/-- An untyped integer constant. -/
abbrev uint (v : Int) : Val := .int (.untyped .int) v

theorem evalExpr_zero (c : Ctx) (env : Env) (e : Expr) (g : St) :
    (evalExpr c 0 env e).run.run g = (.error .fuel, g) := by
  simp [evalExpr]; rfl

theorem unary_c (c : Ctx) (m : Nat) (op : String) (x w : Int) (h : cUnary op x = some w) (g : St) :
    (unary c (m + 1) op (uint x)).run.run g = (.ok (uint w), g) := by
  unfold cUnary at h
  by_cases h1 : op = "-"
  · subst h1; simp at h; subst h; simp [unary]; rfl
  by_cases h2 : op = "+"
  · subst h2; simp at h; subst h; simp [unary]; rfl
  by_cases h3 : op = "^"
  · subst h3; simp at h; subst h; simp [unary]; rfl
  simp [h1, h2, h3] at h

set_option maxHeartbeats 1000000 in
theorem binary_c (c : Ctx) (m : Nat) (op : String) (x y w : Int) (h : cBinary op x y = some w) (g : St) :
    (binary c (m + 1) op (uint x) (uint y)).run.run g = (.ok (uint w), g) := by
  unfold cBinary at h
  by_cases hs : (op == "<<" || op == ">>") = true
  · simp only [hs, ↓reduceIte] at h
    split at h
    · cases h
    rename_i hy
    have hy0 : ¬ y < 0 := by simp at hy; omega
    simp only [binary, hs]
    simp only [Bool.or_eq_true, beq_iff_eq] at hs
    rcases hs with rfl | rfl
    · simp at h; subst h
      simp [asInt, Val.ty, shiftOp, hy0]; rfl
    · simp at h; subst h
      simp [asInt, Val.ty, shiftOp, hy0]; rfl
  · simp only [hs, Bool.false_eq_true, ↓reduceIte] at h
    split at h
    · cases h
    rename_i hz
    simp only [Bool.or_eq_true, beq_iff_eq, not_or] at hs
    have hops : op = "+" ∨ op = "-" ∨ op = "*" ∨ op = "/" ∨ op = "%" ∨ op = "&" ∨ op = "|" ∨ op = "^" ∨
        op = "&^" := by
      revert h; repeat' (first | (split; · intro; simp_all) | skip)
      intro h; simp at h
    rcases hops with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
      (simp at h hz; subst h; rw [binary.eq_2]; simp only [Val.ty, Val.materializeTyped]
       simp (config := {decide := true}) [intOp, hz]; rfl)

/-- The shift of an untyped constant in a constant declaration (`iota` set), as `binary`. -/
theorem iotaShift_c (op : String) (x y w : Int) (hs : (op == "<<" || op == ">>") = true)
    (h : cBinary op x y = some w) (g : St) :
    ((do return Val.int (.untyped .int) (← shiftOp op none x (← asInt (uint y))) : GM Val)).run.run g =
      (.ok (uint w), g) := by
  unfold cBinary at h
  simp only [hs, ↓reduceIte] at h
  split at h
  · cases h
  rename_i hy
  have hy0 : ¬ y < 0 := by simp at hy; omega
  simp only [Bool.or_eq_true, beq_iff_eq] at hs
  rcases hs with rfl | rfl <;> (simp at h; subst h; simp [asInt, shiftOp, hy0]; rfl)

theorem cBinary_ops {op : String} {x y w : Int} (h : cBinary op x y = some w) : op ≠ "&&" ∧ op ≠ "||" := by
  constructor <;> (rintro rfl; simp [cBinary] at h)

theorem cUnary_op {op : String} {x w : Int} (h : cUnary op x = some w) : op ≠ "&" := by
  rintro rfl; simp [cUnary] at h

theorem cOK_eq {w v : Int} (h : cOK w = some v) : v = w := by
  unfold cOK at h; split at h <;> simp_all

theorem height_pos (e : Expr) : 1 ≤ height e := by
  cases e <;> simp [height]

/-- **A tree's evaluation**: from its height on, its untyped value with no effect; below,
    out of fuel. In any context and environment. -/
theorem evalExpr_ctree (c : Ctx) (env : Env) : ∀ (e : Expr) (v : Int), cval e = some v → ∀ (N : Nat) (g : St),
    (height e ≤ N → (evalExpr c N env e).run.run g = (.ok (uint v), g)) ∧
    (N < height e → ((evalExpr c N env e).run.run g).1 = .error .fuel)
  | .intLit u, v, h, N, g => by
    simp only [cval, cOK] at h
    split at h <;> cases h
    cases N with
    | zero => exact ⟨fun h => by simp [height] at h, fun _ => by rw [evalExpr_zero]⟩
    | succ n => exact ⟨fun _ => evalExpr_intLit c n env _ g, fun h => by simp [height] at h⟩
  | .paren e, v, h, N, g => by
    simp only [cval] at h
    cases N with
    | zero => exact ⟨fun h => by simp [height] at h, fun _ => by rw [evalExpr_zero]⟩
    | succ n =>
      rw [evalExpr_paren]
      have := evalExpr_ctree c env e v h n g
      exact ⟨fun hh => this.1 (by simp [height] at hh; omega), fun hh => this.2 (by simp [height] at hh; omega)⟩
  | .unary op e, v, h, N, g => by
    simp only [cval, Option.bind_eq_some_iff] at h
    obtain ⟨x, hx, w, hw, hok⟩ := h
    obtain rfl := cOK_eq hok
    have hop := cUnary_op hw
    cases N with
    | zero => exact ⟨fun h => by simp [height] at h, fun _ => by rw [evalExpr_zero]⟩
    | succ n =>
      rw [evalExpr_unary c n env op e hop]
      have ih := evalExpr_ctree c env e x hx n g
      have h1 := height_pos e
      simp only [height] at ⊢
      refine ⟨fun hh => ?_, fun hh => grun_bind_fuel (ih.2 (by omega))⟩
      obtain ⟨m, rfl⟩ : ∃ m, n = m + 1 := ⟨n - 1, by omega⟩
      rw [grun_bind, ih.1 (by omega)]
      exact unary_c c m op x v hw g
  | .binary op l r, v, h, N, g => by
    simp only [cval, Option.bind_eq_some_iff] at h
    obtain ⟨x, hx, y, hy, w, hw, hok⟩ := h
    obtain rfl := cOK_eq hok
    obtain ⟨hop1, hop2⟩ := cBinary_ops hw
    cases N with
    | zero => exact ⟨fun h => by simp [height] at h, fun _ => by rw [evalExpr_zero]⟩
    | succ n =>
      have ihl := evalExpr_ctree c env l x hx n g
      have ihr := evalExpr_ctree c env r y hy n g
      have h1 := height_pos l
      have h2 := height_pos r
      have hev : evalExpr c (n + 1) env (.binary op l r) = (do
          let a ← evalExpr c n env l
          let b ← evalExpr c n env r
          if env.iota.isSome && (op == "<<" || op == ">>") then
            if let .int (.untyped k) v := a then return .int (.untyped k) (← shiftOp op none v (← asInt b))
          binary c n op a b) := by
        conv => lhs; unfold evalExpr
        (try simp only); rfl
      rw [hev]
      simp only [height] at ⊢
      refine ⟨fun hh => ?_, fun hh => ?_⟩
      · obtain ⟨m, rfl⟩ : ∃ m, n = m + 1 := ⟨n - 1, by omega⟩
        rw [grun_bind, ihl.1 (by omega)]
        simp only
        rw [grun_bind, ihr.1 (by omega)]
        simp only
        by_cases hs : (env.iota.isSome && (op == "<<" || op == ">>")) = true
        · simp only [hs, ↓reduceIte]
          simp only [Bool.and_eq_true] at hs
          exact iotaShift_c op x y v hs.2 hw g
        · simp only [hs, Bool.false_eq_true, ↓reduceIte]
          exact binary_c c m op x y v hw g
      · by_cases hl : n < height l
        · exact grun_bind_fuel (ihl.2 hl)
        · rw [grun_bind, ihl.1 (by omega)]
          exact grun_bind_fuel (ihr.2 (by omega))
  | .ident _, _, h, _, _ | .charLit _, _, h, _, _ | .floatLit .., _, h, _, _ | .strLit _, _, h, _, _
  | .composite .., _, h, _, _ | .selector .., _, h, _, _ | .index .., _, h, _, _ | .sliceExpr .., _, h, _, _
  | .typeAssert .., _, h, _, _ | .call .., _, h, _, _ | .star _, _, h, _, _ | .funcLit .., _, h, _, _
  | .keyValue .., _, h, _, _ | .structType _, _, h, _, _ | .interfaceType _, _, h, _, _
  | .funcType _, _, h, _, _ | .arrayType .., _, h, _, _ | .mapType .., _, h, _, _ | .ellipsis, _, h, _, _
  | .unsupported _, _, h, _, _ => by simp [cval] at h

/-- The value of a literal written by `litOf`. -/
theorem cval_litOf (v : Int) (hv : IntKind.int.represents v = true) : cval (litOf v) = some v := by
  have hb : v.natAbs < 2 ^ cBits ∧ (-v).natAbs < 2 ^ cBits := by
    have := represents_bounds hv
    simp only [cBits]
    constructor <;> omega
  unfold litOf
  split
  · simp [cval, cOK, cUnary, hb.1]
  · simp [cval, cOK, hb.1]

/-- A foldable expression and its fold have the same value. -/
theorem foldable_val {e : Expr} (h : foldable e = true) :
    ∃ v, cval e = some v ∧ cval (foldV e) = some v ∧ height (foldV e) ≤ height e := by
  unfold foldable at h
  split at h
  · rename_i v hv
    simp only [Bool.and_eq_true, decide_eq_true_eq] at h
    refine ⟨v, hv, ?_, ?_⟩ <;> simp only [foldV, hv]
    · exact cval_litOf v h.1
    · exact h.2
  · cases h

/-! ## A list of trees, as `evalArgs` evaluates it -/

/-- The largest height of a list of expressions. -/

theorem mapM_cons_some {e : Expr} {es : List Expr} {vs : List Int} (h : (e :: es).mapM cval = some vs) :
    ∃ v, cval e = some v ∧ ∃ ws, es.mapM cval = some ws ∧ vs = v :: ws := by
  rcases hv : cval e with _ | v
  · simp [List.mapM_cons, hv] at h
  rcases hws : es.mapM cval with _ | ws
  · simp [List.mapM_cons, hv, hws] at h
  simp [List.mapM_cons, hv, hws] at h
  exact ⟨v, rfl, ws, rfl, h.symm⟩

theorem mapM_ctree (c : Ctx) (env : Env) (n : Nat) : ∀ (es : List Expr) (vs : List Int),
    es.mapM cval = some vs → ∀ g,
      (hmax es ≤ n → (es.mapM (evalExpr c n env)).run.run g = (.ok (vs.map uint), g)) ∧
      (n < hmax es → ((es.mapM (evalExpr c n env)).run.run g).1 = .error .fuel)
  | [], vs, h, g => by
    simp at h; subst h
    exact ⟨fun _ => rfl, fun h => by simp [hmax] at h⟩
  | e :: es, vs, h, g => by
    obtain ⟨v, hv, ws, hws, rfl⟩ := mapM_cons_some h
    have he := evalExpr_ctree c env e v hv n g
    have ih := mapM_ctree c env n es ws hws g
    simp only [hmax, List.foldr_cons] at ⊢ ih
    refine ⟨fun hh => ?_, fun hh => ?_⟩
    · simp only [List.mapM_cons, grun_bind]
      rw [he.1 (by omega)]
      simp only
      rw [ih.1 (by omega)]
      rfl
    · simp only [List.mapM_cons]
      by_cases h1 : n < height e
      · exact grun_bind_fuel (he.2 h1)
      · rw [grun_bind, he.1 (by omega)]
        exact grun_bind_fuel (ih.2 (by omega))

theorem evalArgs_ctree (c : Ctx) (env : Env) (es : List Expr) (vs : List Int) (h : es.mapM cval = some vs)
    (N : Nat) (g : St) :
    (hmax es + 1 ≤ N → (evalArgs c N env es).run.run g = (.ok (vs.map uint), g)) ∧
    (N < hmax es + 1 → ((evalArgs c N env es).run.run g).1 = .error .fuel) := by
  cases N with
  | zero => exact ⟨fun h => by omega, fun _ => by simp [evalArgs]; rfl⟩
  | succ n =>
    have hm := mapM_ctree c env n es vs h g
    match es, vs, h with
    | [e], vs, h =>
      obtain ⟨v, hv, ws, hws, rfl⟩ := mapM_cons_some h
      simp only [List.mapM_nil, Option.pure_def, Option.some.injEq] at hws
      subst hws
      have he := evalExpr_ctree c env e v hv n g
      simp only [hmax, List.foldr_cons, List.foldr_nil] at ⊢
      refine ⟨fun hh => ?_, fun hh => ?_⟩
      · simp only [evalArgs, grun_bind]; rw [he.1 (by omega)]; rfl
      · simp only [evalArgs]; exact grun_bind_fuel (he.2 (by omega))
    | [], vs, h => simpa [evalArgs] using hm
    | a :: b :: es, vs, h => simpa [evalArgs] using hm

theorem mapM_cval_fold : ∀ (es : List Expr), es.all foldable = true →
    ∃ vs, es.mapM cval = some vs ∧ (es.map foldV).mapM cval = some vs ∧ hmax (es.map foldV) ≤ hmax es
  | [], _ => ⟨[], rfl, rfl, Nat.le_refl _⟩
  | e :: es, h => by
    simp only [List.all_cons, Bool.and_eq_true] at h
    obtain ⟨v, hv, hfv, hhv⟩ := foldable_val h.1
    obtain ⟨vs, h1, h2, h3⟩ := mapM_cval_fold es h.2
    refine ⟨v :: vs, ?_, ?_, ?_⟩
    · simp [List.mapM_cons, hv, h1]
    · simp [List.mapM_cons, hfv, h2]
    · simp only [List.map_cons, hmax, List.foldr_cons] at h3 ⊢; omega

/-! ## Relating runs: `GSim 0` -/

/-- A run related to itself at the same depth. -/
theorem sim_refl0 (x : GM α) : GSim 0 x x := ⟨fun _ _ => rfl⟩

theorem shift_zero (s : St) : shift 0 s = s := rfl

/-- `GSim 0`, read as equality of runs. -/
theorem gsim0 {x y : GM α} (h : GSim 0 x y) (s : St) (hs : GNotFuel (x.run.run s).1) :
    y.run.run s = x.run.run s := by
  have := h.prop s hs
  rw [shift_zero, shift_zero] at this
  rw [this]; rfl

/-- Two lists of trees with the same values: where the first's evaluation does not run
    out of fuel, the second's at depth `N'` gives the same, if `N'` reaches its height
    whenever `N` reaches the first's. -/
theorem sim_evalArgs (c : Ctx) (env : Env) {es es' : List Expr} {vs : List Int}
    (h : es.mapM cval = some vs) (h' : es'.mapM cval = some vs) {N N' : Nat}
    (hN : hmax es + 1 ≤ N → hmax es' + 1 ≤ N') :
    GSim 0 (evalArgs c N env es) (evalArgs c N' env es') := by
  refine ⟨fun g hg => ?_⟩
  rw [shift_zero, shift_zero]
  have h1 := evalArgs_ctree c env es vs h N g
  have h2 := evalArgs_ctree c env es' vs h' N' g
  have hN0 : hmax es + 1 ≤ N := by
    by_cases hc : hmax es + 1 ≤ N
    · exact hc
    · rw [h1.2 (by omega)] at hg; exact hg.elim
  rw [h1.1 hN0, h2.1 (hN hN0)]

/-! ## Statements -/

/-- An untyped `var` declaration of one spec, at depths `n ≤ n'`, with related values. -/
theorem sim_varDecl (c : Ctx) {n n' : Nat} (env : Env) (names : List String) (vals vals' : List Expr)
    (hv : ∀ (a b : Expr), vals ≠ [.index a [b]]) (hv' : ∀ (a b : Expr), vals' ≠ [.index a [b]])
    (hne : vals ≠ []) (hne' : vals' ≠ []) (hle : n ≤ n')
    (ha : GSim 0 (evalArgs c n env vals) (evalArgs c n' env vals')) :
    GSim 0 (execStmt c (n + 1) env (.decl (.value false [.mk names none vals])))
      (execStmt c (n' + 1) env (.decl (.value false [.mk names none vals']))) := by
  have hs := simAll c 0 n n' hle
  unfold execStmt
  simp only [List.forIn_cons, List.forIn_nil, Option.mapM_none]
  split
  · exact absurd rfl hne
  · exact absurd rfl (hv _ _)
  split
  · exact absurd rfl hne'
  · exact absurd rfl (hv' _ _)
  refine sim_bind (sim_bind (sim_bind ha fun vs => sim_bind (sim_pure _) fun t => sim_bind
    (sim_forIn _ _ fun x s => sim_bind (hs.declValue _ _) fun v => sim_bind (sim_refl0 _) fun _ => sim_pure _)
    fun _ => sim_pure _) fun r => ?_) fun _ => sim_pure _
  cases r <;> exact sim_pure _

/-- What `foldS` does to a statement: nothing, or it folds an untyped `var` declaration of
    foldable values. -/
theorem foldS_cases (s : Stmt) : foldS s = s ∨ ∃ names vals, s = .decl (.value false [.mk names none vals]) ∧
    vals ≠ [] ∧ vals.all foldable = true ∧ foldS s = .decl (.value false [.mk names none (vals.map foldV)]) := by
  unfold foldS
  split
  · rename_i names vals
    split
    · rename_i h
      simp only [Bool.and_eq_true, Bool.not_eq_true', List.isEmpty_eq_false_iff] at h
      exact .inr ⟨names, vals, rfl, h.1, h.2, rfl⟩
    · exact .inl rfl
  · exact .inl rfl

theorem not_index_of_foldable {vals : List Expr} (h : vals.all foldable = true) (a b : Expr) :
    vals ≠ [.index a [b]] := by
  rintro rfl; simp [foldable, cval] at h

theorem not_index_of_fold {vals : List Expr} (h : vals.all foldable = true) (a b : Expr) :
    vals.map foldV ≠ [.index a [b]] := by
  intro he
  match vals, h, he with
  | [e], h, he =>
    simp only [List.all_cons, List.all_nil, Bool.and_true, List.map_cons, List.map_nil,
      List.cons.injEq, and_true] at h he
    obtain ⟨v, -, hv, -⟩ := foldable_val h
    rw [he] at hv; simp [cval] at hv
  | _ :: _ :: _, _, he => simp at he

theorem hmax_pos {es : List Expr} (h : es ≠ []) : 1 ≤ hmax es := by
  match es, h with
  | e :: es, _ => simp only [hmax, List.foldr_cons]; have := height_pos e; omega

/-- **S2, one statement**: the folded statement at depth `d`, where it does not run out of
    fuel, does what the transpiler's does at any depth from `d + foldD s` on. -/
theorem execStmt_fold_lit (c : Ctx) (env : Env) (s : Stmt) {d d' : Nat} (hd : d + foldD s ≤ d') :
    GSim 0 (execStmt c d env (foldS s)) (execStmt c d' env s) := by
  rcases foldS_cases s with h | ⟨names, vals, rfl, hne, hall, hf⟩
  · rw [h]; exact (simAll c 0 d d' (by omega)).execStmt env s
  rw [hf]
  cases d with
  | zero => exact sim_of_fuel fun g => by simp [execStmt]; exact id
  | succ n =>
    obtain ⟨n', rfl⟩ : ∃ n', d' = n' + 1 := ⟨d' - 1, by omega⟩
    obtain ⟨vs, h1, h2, h3⟩ := mapM_cval_fold vals hall
    simp only [foldD] at hd
    refine sim_varDecl c env names _ _ (not_index_of_fold hall) (not_index_of_foldable hall)
      (by simpa using hne) hne (by omega) (sim_evalArgs c env h2 h1 fun hh => ?_)
    have := hmax_pos (es := vals.map foldV) (by simpa using hne)
    show hmax vals + 1 ≤ n'
    omega

/-- **S1, one statement**: the transpiler's statement at depth `d`, where it does not run out
    of fuel, does what the folded one does at the same depth. -/
theorem execStmt_fold_tree (c : Ctx) (env : Env) (s : Stmt) (d : Nat) :
    GSim 0 (execStmt c d env s) (execStmt c d env (foldS s)) := by
  rcases foldS_cases s with h | ⟨names, vals, rfl, hne, hall, hf⟩
  · rw [h]; exact sim_refl0 _
  rw [hf]
  cases d with
  | zero => exact sim_of_fuel fun g => by simp [execStmt]; exact id
  | succ n =>
    obtain ⟨vs, h1, h2, h3⟩ := mapM_cval_fold vals hall
    exact sim_varDecl c env names _ _ (not_index_of_foldable hall) (not_index_of_fold hall)
      hne (by simpa using hne) (Nat.le_refl _) (sim_evalArgs c env h1 h2 fun hh => by omega)

/-! ## `main`'s body -/

/-- `forIn` over two lists given as a list of pairs, related pair by pair. -/
theorem sim_forInPairs {k : Nat} {β : Type} {f : γ → β → GM (ForInStep β)} {g : δ → β → GM (ForInStep β)} :
    ∀ (ps : List (γ × δ)), (∀ p ∈ ps, ∀ b, GSim k (f p.1 b) (g p.2 b)) → ∀ b : β,
      GSim k (forIn (ps.map Prod.fst) b f) (forIn (ps.map Prod.snd) b g)
  | [], _, b => sim_pure _
  | p :: ps, hf, b => by
    simp only [List.map_cons, List.forIn_cons]
    refine sim_bind (hf p (by simp) b) fun r => ?_
    cases r with
    | done b => exact sim_pure _
    | yield b => exact sim_forInPairs ps (fun q hq => hf q (by simp [hq])) b

theorem sim_execStmts (c : Ctx) {n n' : Nat} (ps : List (Stmt × Stmt))
    (hR : ∀ p ∈ ps, ∀ env, GSim 0 (execStmt c n env p.1) (execStmt c n' env p.2)) (env : Env) :
    GSim 0 (execStmts c (n + 1) env (ps.map Prod.fst)) (execStmts c (n' + 1) env (ps.map Prod.snd)) := by
  unfold execStmts
  exact sim_bind (sim_forInPairs ps (fun p hp b => sim_bind (hR p hp b) fun e => sim_pure (ForInStep.yield e)) env)
    fun e => sim_pure e

theorem foldD_le : ∀ (ss : List Stmt), ∀ s ∈ ss, foldD s ≤ foldDepth ss
  | [], _, h => by simp at h
  | s :: ss, x, h => by
    simp only [foldDepth, List.foldr_cons] at ⊢
    rcases List.mem_cons.mp h with rfl | h
    · omega
    · have := foldD_le ss x h; simp only [foldDepth] at this; omega

/-- **`main`'s body, S2**: the folded body at depth `d`, where it does not run out of fuel,
    runs as the transpiler's at any depth from `d + foldDepth ss` on: the same result and
    the same state, in any context. -/
theorem execStmts_fold_lit (c : Ctx) (env : Env) (ss : List Stmt) {d d' : Nat} (hd : d + foldDepth ss ≤ d') :
    GSim 0 (execStmts c d env (foldSs ss)) (execStmts c d' env ss) := by
  cases d with
  | zero => exact sim_of_fuel fun g => by simp [execStmts]; exact id
  | succ n =>
    obtain ⟨n', rfl⟩ : ∃ n', d' = n' + 1 := ⟨d' - 1, by omega⟩
    have h := sim_execStmts c (n := n) (n' := n') (ss.map fun s => (foldS s, s)) (fun p hp env => by
      obtain ⟨s, hs, rfl⟩ := List.mem_map.mp hp
      exact execStmt_fold_lit c env s (by have := foldD_le ss s hs; omega)) env
    simpa [foldSs, Function.comp_def] using h

/-- **`main`'s body, S1**: the transpiler's body at depth `d`, where it does not run out of
    fuel, runs as the folded one at the same depth. -/
theorem execStmts_fold_tree (c : Ctx) (env : Env) (ss : List Stmt) (d : Nat) :
    GSim 0 (execStmts c d env ss) (execStmts c d env (foldSs ss)) := by
  cases d with
  | zero => exact sim_of_fuel fun g => by simp [execStmts]; exact id
  | succ n =>
    have h := sim_execStmts c (n := n) (n' := n) (ss.map fun s => (s, foldS s)) (fun p hp env => by
      obtain ⟨s, -, rfl⟩ := List.mem_map.mp hp
      exact execStmt_fold_tree c env s n) env
    simpa [foldSs, Function.comp_def] using h

end Gala.M6
