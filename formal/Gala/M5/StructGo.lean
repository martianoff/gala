/-
  # M5, step 4a: GoCore's runs of the standard library code a struct's lowering reaches

  `std.NewImmutable(x)` and `x.Get()` of an `Immutable[T]`, as `stdExcerpt` declares them,
  run in GoCore for whole programs.
-/
import Gala.M5.CallBase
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
def getMethod (fi : Nat) : Method := { file := fi, recvName := "i", ptr := false, recvTParams := ["T"], sig := getSig, body := some getBody }

/-- The file of `p` that declares `Immutable` (`immutable.gen.go`): `0` in the lowering's
    excerpt, another index in the whole standard library. -/
def immFile (p : PkgCtx) : Nat :=
  match p.objs.get? "Immutable" with
  | some (.type fi _) => fi
  | _ => 0

/-- **The standard library of `cx` holds `stdExcerpt`'s part** the lowered code reaches:
    `Immutable`, `NewImmutable` and `Immutable.Get`, declared as there, in one file
    (`immFile p`). The package may declare more; nothing here says what. -/
structure StdOK (cx : Ctx) (p : PkgCtx) : Prop where
  pkg : cx.pkgs.get? stdPath = some p
  imm : p.objs.get? "Immutable" = some (.type (immFile p) immSpec)
  newImm : p.objs.get? "NewImmutable" = some (.func (immFile p) immTps newImmSig (some newImmBody))
  get : p.methods.get? "Immutable.Get" = some (getMethod (immFile p))

/-- The environment of `std`'s file with `T` bound to `t`. -/
def immEnv (fi : Nat) (t : Ty) : Env := { pkg := stdPath, file := fi, tenv := [("T", t)] }

theorem evalType_T (cx : Ctx) (n : Nat) (t : Ty) (targs : List Ty) (g : St) :
    (evalType cx (n + 2) { pkg := stdPath, file := immFile p, tenv := [("T", t)], targs } (.ident "T")).run.run g =
      (.ok t, g) := by
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [Env.lookup]
  rfl
/-- `struct { value T }` with `T` bound to `t`. -/
theorem evalType_immStruct (cx : Ctx) (n : Nat) (t : Ty) (g : St) :
    (evalType cx (n + 3) { pkg := stdPath, file := immFile p, tenv := [("T", t)] }
      (.structType [.mk ["value"] (.ident "T")])).run.run g = (.ok (.struct_ [("value", t)]), g) := by
  rw [evalType.eq_2]
  simp only [fieldTypes, List.flatMap_cons, List.flatMap_nil, List.map_cons, List.map_nil,
    List.append_nil, grun_bind, ExceptT.run_pure, StateT.run_pure]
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

/-- `T` in an environment of `std` binding it to `t`, no local named `T`. -/
theorem evalType_T' (cx : Ctx) (n : Nat) (env : Env) (t : Ty) (g : St)
    (hl : env.lookup "T" = none) (ht : env.tenv = [("T", t)]) :
    (evalType cx (n + 2) env (.ident "T")).run.run g = (.ok t, g) := by
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [hl, ht]
  rfl

/-- **`Immutable[T]` in `std`**, `T` bound to `t`: the type `std.Immutable[t]`. -/
theorem evalType_immE {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (t : Ty) (g : St)
    (hpk : env.pkg = stdPath) (hl : env.lookup "T" = none) (hli : env.lookup "Immutable" = none)
    (ht : env.tenv = [("T", t)]) :
    (evalType cx (n + 4) env (immE (.ident "T"))).run.run g = (.ok (immTy t), g) := by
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
  simp [hli, hown, h1, h2, immSpec, immTps, evalType_T' cx n env t _ hl ht]
  rfl

mutual
theorem ty_beq_refl : ∀ t : Ty, Ty.beq t t = true
  | .int a => by cases a <;> rfl
  | .bool => by simp [Ty.beq]
  | .string => by simp [Ty.beq]
  | .untyped a => by cases a <;> rfl
  | .named p n as => by simp [Ty.beq, tys_beq_refl as]
  | .ptr a => by simp [Ty.beq, ty_beq_refl a]
  | .struct_ fs => by simp [Ty.beq, fields_beq_refl fs]
  | .iface ms => by simp [Ty.beq, fields_beq_refl ms]
  | .func_ ps rs v => by simp [Ty.beq, tys_beq_refl ps, tys_beq_refl rs]
  | .tuple as => by simp [Ty.beq, tys_beq_refl as]
  | .slice a => by simp [Ty.beq, ty_beq_refl a]
  | .array n a => by simp [Ty.beq, ty_beq_refl a]
  | .float a => by simp [Ty.beq]
  | .map a b => by simp [Ty.beq, ty_beq_refl a, ty_beq_refl b]
theorem tys_beq_refl : ∀ ts : List Ty, Ty.beqs ts ts = true
  | [] => by simp [Ty.beqs]
  | t :: ts => by simp [Ty.beqs, ty_beq_refl t, tys_beq_refl ts]
theorem fields_beq_refl : ∀ fs : List (String × Ty), Ty.beqFields fs fs = true
  | [] => by simp [Ty.beqFields]
  | (n, t) :: fs => by simp [Ty.beqFields, ty_beq_refl t, fields_beq_refl fs]
end

theorem ty_beq_self (t : Ty) : (t == t) = true := ty_beq_refl t

/-- A typed value of type `t` assigned to a `t`: itself. -/
theorem convert_same (cx : Ctx) (n : Nat) (w : Val) (g : St) (hw : w.materializeTyped = w) :
    (convert cx (n + 1) w.ty w).run.run g = (.ok w, g) := by
  rw [convert.eq_2]
  simp [hw, ty_beq_self]
  rfl

/-- **`Immutable[T]{value: v}`**, `T` bound to `t` and `v` a local holding a typed `w` of
    type `t`: the struct holding `w`. -/
theorem composite_imm {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (t : Ty) (g : St)
    (z : Val) (hz : (zero cx (n + 4) t).run.run g = (.ok z, g))
    (cell : Nat) (w : Val) (hl : env.lookup "v" = some cell) (hc : g.cells[cell]? = some w)
    (hwt : w.ty = t) (hw : w.materializeTyped = w) (hp : ∀ what, w ≠ .poison what) :
    (composite cx (n + 5) env (immTy t) [.keyValue (.ident "value") (.ident "v")]).run.run g =
      (.ok (.struct_ (immTy t) [w]), g) := by
  rw [composite.eq_def]
  simp only [grun_bind, underlying_imm h n t g]
  subst hwt
  have he := evalExpr_local cx (n + 3) env "v" cell w g hl hc hp (by decide)
  have hcv := convert_same cx (n + 3) w g hw
  simp only [show n + 3 + 1 = n + 4 from rfl] at he hcv
  simp [grun_bind, hz, List.findIdx?, List.findIdx?.go]
  simp only [Functor.map, Except.map]
  simp only [he]
  simp only [hcv]
  rfl

/-- **`NewImmutable`'s body**, `T` bound to `t` and `v` holding a typed `w` of type `t`:
    it returns `Immutable[t]{value: w}`. -/
theorem newImm_body {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (t : Ty) (g : St)
    (hpk : env.pkg = stdPath) (hlT : env.lookup "T" = none) (hli : env.lookup "Immutable" = none)
    (ht : env.tenv = [("T", t)])
    (z : Val) (hz : (zero cx (n + 4) t).run.run g = (.ok z, g))
    (cell : Nat) (w : Val) (hl : env.lookup "v" = some cell) (hc : g.cells[cell]? = some w)
    (hwt : w.ty = t) (hw : w.materializeTyped = w) (hp : ∀ what, w ≠ .poison what) :
    (execStmts cx (n + 9) env newImmBody).run.run g = (.error (.ret [.struct_ (immTy t) [w]]), g) := by
  rw [newImmBody, show n + 9 = (n + 8) + 1 from rfl, execStmts_cons,
    show n + 8 = (n + 5) + 3 from rfl, execStmt_ret]
  have hv : (evalExpr cx (n + 6) env (.composite (some (immE (.ident "T")))
      [.keyValue (.ident "value") (.ident "v")])).run.run g = (.ok (.struct_ (immTy t) [w]), g) := by
    rw [evalExpr.eq_def]
    have he := evalType_immE h (n + 1) env t g hpk hlT hli ht
    simp only [immE] at he
    simp only [immE, grun_bind]
    rw [he]
    exact composite_imm h n env t g z hz cell w hl hc hwt hw hp
  rw [show n + 5 + 1 = n + 6 from rfl, hv]
  rfl

/-- `NewImmutable`'s environment, `T` bound to `t`. -/
def newImmEnv (fi : Nat) (t : Ty) : Env := { pkg := stdPath, file := fi, tenv := [("T", t)], targs := [t] }

/-- **`NewImmutable[t](w)` called**: one step, a new cell holding `w` converted to `t`
    (`w'`), and the result `Immutable[t]{value: w'}`, with no deferred call left. -/
theorem callBody_newImm {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (w w' z : Val) (g : St)
    (k : Nat) (hk : g.steps = k + 1)
    (hcv : ∀ g', (convert cx (n + 9) t w).run.run g' = (.ok w', g'))
    (hwt : w'.ty = t) (hw : w'.materializeTyped = w') (hp : ∀ what, w' ≠ .poison what)
    (hz : ∀ g', (zero cx (n + 4) t).run.run g' = (.ok z, g')) :
    (callBody cx (n + 10) (newImmEnv (immFile p) t) newImmSig (some newImmBody) none [w] false).run.run g =
      (.ok [.struct_ (immTy t) [w']],
        { g with steps := k, cells := g.cells.push w', types := g.types.push t }) := by
  have hT : ∀ g', (evalType cx (n + 9) (newImmEnv (immFile p) t) (.ident "T")).run.run g' = (.ok t, g') :=
    fun g' => evalType_T' cx (n + 7) (newImmEnv (immFile p) t) t g' (by simp [newImmEnv, Env.lookup]) rfl
  have hI : ∀ g', (evalType cx (n + 9) (newImmEnv (immFile p) t) (immE (.ident "T"))).run.run g' = (.ok (immTy t), g') :=
    fun g' => evalType_immE h (n + 5) (newImmEnv (immFile p) t) t g' rfl (by simp [newImmEnv, Env.lookup])
      (by simp [newImmEnv, Env.lookup]) rfl
  rw [show n + 10 = (n + 9).succ from rfl, newImmSig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [List.flatMap_cons, List.isEmpty_cons, List.isEmpty_nil, Bool.false_eq_true, ite_false, ite_true,
    List.map_cons, List.map_nil, List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil,
    bne_self_eq_false, List.zip_cons_cons, List.zip_nil_right, List.forIn_cons, List.forIn_nil,
    grun_bind, hT, hI, hcv, allocAs_run, List.mapM_cons, List.mapM_nil, run_pureM, emptyStr_isEmpty,
    Bool.not_true, gtryCatch, gget_run, gmodify_run]
  have hv : ("v" : String) ≠ "_" := by decide
  have hb := newImm_body h n ((newImmEnv (immFile p) t).push.bind "v" g.cells.size) t
    { g with cells := g.cells.push w', types := g.types.push t, steps := k, defers := [] :: g.defers }
    (env_bind_parts _ _ _).1 (by rw [Env.lookup_bind _ _ _ _ hv, Env.lookup_push]; simp [newImmEnv, Env.lookup])
    (by rw [Env.lookup_bind _ _ _ _ hv, Env.lookup_push]; simp [newImmEnv, Env.lookup])
    (env_bind_parts _ _ _).2 z (hz _) g.cells.size w' (by rw [Env.lookup_bind _ _ _ _ hv]; simp)
    (by simp) hwt hw hp
  rw [hb]
  have hcs : ∀ g', (convert cx (n + 9) (immTy t) (.struct_ (immTy t) [w'])).run.run g' =
      (.ok (.struct_ (immTy t) [w']), g') := fun g' => by
    have := convert_same cx (n + 8) (.struct_ (immTy t) [w']) g' rfl
    simpa only [Val.ty] using this
  simp [hcs, gget_run, gmodify_run, grun_bind, id_pure]
  rfl

/-- `NewImmutable` as a value: the function `std` declares. -/
def newImmFn (ft : Ty) : Val := .func_ ft (some (.decl stdPath "NewImmutable" []))

/-- `std`'s environment for inferring `NewImmutable`'s type argument. -/
def stdDEnv (fi : Nat) : Env := { pkg := stdPath, file := fi }

/-- **`std.NewImmutable(w)` called** with no type argument written, inference giving `t`:
    `NewImmutable[t]`'s body runs (`callBody_newImm`). -/
theorem callValue_newImm {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (ft t : Ty) (w : Val) (g : St)
    (hinf : (inferTArgs (typeDefs cx (stdDEnv (immFile p))) (noCoreType cx (stdDEnv (immFile p))) immTps newImmSig [] [w] false).run.run g =
      (.ok [t], g)) :
    (callValue cx (n + 11) (newImmFn ft) [w] false).run.run g =
      (callBody cx (n + 10) (newImmEnv (immFile p) t) newImmSig (some newImmBody) none [w] false).run.run g := by
  have h1 := h.pkg; have h2 := h.newImm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hlib : libFuncs.contains "NewImmutable" = false := by decide
  unfold callValue
  simp only [newImmFn, beq_self_eq_true, hlib, Bool.and_false, Bool.false_eq_true, ite_false, grun_bind,
    pkgCtx]
  simp [immTps, fieldListNames, stdDEnv] at hinf ⊢
  simp [h1, h2, id_pure, hinf, bindTParams, fieldListNames, newImmEnv, grun_bind, immTps]

/-- `std.NewImmutable`, as the lowering writes it. -/
def newImmSel : Expr := .selector (.ident "std") "NewImmutable"

/-- **`std.NewImmutable(a)` in a file importing `std`**, `std` no local and `a` naming no
    generic function: its argument evaluated, then `NewImmutable` called (`callValue_newImm`). -/
theorem evalCall_newImm {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (a : Expr) (g : St)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hgr : genericRef? cx env a = none) :
    (evalCall cx (n + 2) env newImmSel [a] false).run.run g =
      (do callValue cx (n + 1) (newImmFn (.func_ [] [] false)) (← evalArgs cx (n + 1) env [a]) false).run.run g := by
  have h1 := h.pkg; have h2 := h.newImm; have h3 := h.imm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2 h3
  have hc : cx.pkgs.contains stdPath = true := by simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  have hty : (typeOf? cx (n + 1) env newImmSel).run.run g = (.ok none, g) := by
    unfold typeOf?
    simp [newImmSel, hq, himp, h1, h2]
    rfl
  have hdf : (declaredFunc? cx (n + 1) env newImmSel).run.run g =
      (.ok (some (newImmFn (.func_ [] [] false))), g) := by
    unfold declaredFunc?
    simp [newImmSel, hq, himp, h1, h2, newImmFn]
    rfl
  have hgen : genericArgsNeeded cx env (newImmFn (.func_ [] [] false)) [a] false = false := by
    simp [genericArgsNeeded, newImmFn, h1, h2, hgr]
  rw [evalCall.eq_2]
  simp only [grun_bind, hty]
  simp only [newImmSel, hq, himp, Option.isNone_none, ite_true, hc]
  simp (config := { decide := true }) only [stdPath, ite_false]
  simp only [newImmSel] at hdf
  rw [grun_bind, hdf]
  simp [hgen, grun_bind]

mutual
/-- The zero value of a kind's type. -/
def zeroOf : Kind → Val
  | .int => .int intTy 0 | .bool => .bool .bool false | .str => .str .string ""
  | .struct_ s fs => .struct_ (.named "main" s []) (zerosOf fs)
  | .sealed_ T cs => .struct_ (.named "main" T []) (sealedWs cs [] [] 0)
/-- The zero values of a struct's fields: a `val` field's is `Immutable[T]{value: zero}`. -/
def zerosOf : Fields → List Val
  | .nil => []
  | .cons _ m k r => (if m then zeroOf k else .struct_ (immTy (kindTy k)) [zeroOf k]) :: zerosOf r
end

theorem zeroOf_bkind (b : BKind) : zeroOf b.kind = b.zero := by cases b <;> rfl

theorem zero_base (cx : Ctx) (n : Nat) (k : Kind) (hb : k.base = true) (g : St) :
    (zero cx (n + 2) (kindTy k)).run.run g = (.ok (zeroOf k), g) := by
  cases k <;> simp [Kind.base] at hb <;> (rw [zero.eq_2]; simp [kindTy, grun_bind]; unfold underlying; rfl)

/-- `NewImmutable`'s type argument for an argument related to a value of a base kind `k`:
    `k`'s type, from the argument's type or an untyped constant's default type. -/
theorem inferTArgs_newImm_kind (cx : Ctx) {v : Spec.Val} {w : Val} {k : Kind} (hv : VRel v w)
    (hk : valKind v = some k) (g : St) :
    (inferTArgs (typeDefs cx (stdDEnv (immFile p))) (noCoreType cx (stdDEnv (immFile p))) immTps newImmSig [] [w] false).run.run g =
      (.ok [kindTy k], g) := by
  have hnc : noCoreType cx (stdDEnv (immFile p)) (.ident "any") = true := by simp [noCoreType]
  cases hv <;> simp only [valKind, Option.some.injEq] at hk <;> subst hk
  · exact inferTArgs_newImm_typed _ _ _ rfl g
  · exact inferTArgs_newImm_untyped _ _ hnc _ .int rfl _ rfl (by decide) (by decide) g
  · exact inferTArgs_newImm_typed _ _ _ rfl g
  · exact inferTArgs_newImm_untyped _ _ hnc _ .bool rfl _ rfl (by decide) (by decide) g
  · exact inferTArgs_newImm_typed _ _ _ rfl g
  · exact inferTArgs_newImm_untyped _ _ hnc _ .string rfl _ rfl (by decide) (by decide) g

/-- An argument related to a value of a base kind `k`, converted to `k`'s type: typed, of
    that type, no poison. -/
theorem defaultVal_kind {v : Spec.Val} {w : Val} {k : Kind} (hv : VRel v w) (hk : valKind v = some k) :
    (defaultVal w).ty = kindTy k ∧ (defaultVal w).materializeTyped = defaultVal w ∧
      ∀ what, defaultVal w ≠ .poison what := by
  cases hv <;> simp only [valKind, Option.some.injEq] at hk <;> subst hk <;>
    simp [defaultVal, Val.ty, kindTy, Val.materializeTyped, UKind.default]

/-- **`std.NewImmutable(w)` called, `w` related to a value of a base kind `k`**: one step,
    a new cell of `k`'s type holding `w` typed, and the result `Immutable[k]{value: w}`. -/
theorem callValue_newImm_kind {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (ft : Ty) {v : Spec.Val}
    {w : Val} {k : Kind} (hv : VRel v w) (hk : valKind v = some k) (g : St) (j : Nat) (hj : g.steps = j + 1) :
    (callValue cx (n + 11) (newImmFn ft) [w] false).run.run g =
      (.ok [.struct_ (immTy (kindTy k)) [defaultVal w]],
        { g with steps := j, cells := g.cells.push (defaultVal w), types := g.types.push (kindTy k) }) := by
  have hb := valKind_base hk
  obtain ⟨hty, hmat, hpo⟩ := defaultVal_kind hv hk
  rw [callValue_newImm h n ft (kindTy k) w g (inferTArgs_newImm_kind cx hv hk g)]
  exact callBody_newImm h n (kindTy k) w (defaultVal w) (zeroOf k) g j hj
    (fun g' => convert_kind cx (n + 7) v w k g' hv hk) hty hmat hpo (fun g' => zero_base cx (n + 2) k hb g')

/-! ### `Get` -/

/-- An `Immutable[t]`'s `value` field: `w`, at index 0. -/
theorem field_imm_value {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (w : Val) (g : St) :
    (field? cx (n + 5) (.struct_ (immTy t) [w]) "value").run.run g = (.ok (some (w, 0, t)), g) := by
  unfold field?
  simp only [grun_bind, underlying_imm h n t g]
  simp [List.findIdx?, List.findIdx?.go]
  rfl

/-- An `Immutable[t]` has no field `Get`. -/
theorem field_imm_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (w : Val) (g : St) :
    (field? cx (n + 5) (.struct_ (immTy t) [w]) "Get").run.run g = (.ok none, g) := by
  unfold field?
  simp only [grun_bind, underlying_imm h n t g]
  simp [List.findIdx?, List.findIdx?.go]
  rfl

/-- `Get` is in `Immutable[t]`'s method set. -/
theorem methodSet_imm_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (t : Ty) :
    methodSet cx (immTy t) "Get" = some (stdPath, "Immutable", [t], (getMethod (immFile p))) := by
  simp only [methodSet, immTy, methodOf]
  rw [show toString "Immutable" ++ toString "." ++ toString "Get" = "Immutable.Get" from rfl]
  have h1 := h.pkg; have h2 := h.get
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  simp [h1, h2, getMethod]

/-- **`i.value`**, `i` a local holding `Immutable[t]{value: w}`: `w`. -/
theorem evalExpr_imm_value {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (t : Ty) (w : Val)
    (g : St) (cell : Nat) (hl : env.lookup "i" = some cell) (hc : g.cells[cell]? = some (.struct_ (immTy t) [w])) :
    (evalExpr cx (n + 8) env (.selector (.ident "i") "value")).run.run g = (.ok w, g) := by
  rw [evalExpr.eq_def]
  simp only
  unfold selector
  simp only [hl, Option.isNone_some, Bool.false_eq_true, ite_false, grun_bind]
  unfold operand
  simp only [hl, grun_bind, loadCell, gget_run, hc]
  unfold selectOn
  simp [grun_bind, id_pure, field_imm_value h n t w]

/-- **`Get`'s body**, `i` holding `Immutable[t]{value: w}`: it returns `w`. -/
theorem get_body {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (t : Ty) (w : Val)
    (g : St) (cell : Nat) (hl : env.lookup "i" = some cell) (hc : g.cells[cell]? = some (.struct_ (immTy t) [w]))
    (hres : w.results = [w]) :
    (execStmts cx (n + 11) env getBody).run.run g = (.error (.ret [w]), g) := by
  rw [getBody, show n + 11 = (n + 10) + 1 from rfl, execStmts_cons, show n + 10 = (n + 7) + 3 from rfl,
    execStmt_ret, show n + 7 + 1 = n + 8 from rfl, evalExpr_imm_value h n env t w g cell hl hc]
  simp only [hres]

/-- **`Get` called on `Immutable[t]{value: w}`**, `w` a typed value of type `t`: one step,
    a new cell for the receiver, and the result `w`. -/
theorem callMethod_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (w : Val) (g : St)
    (k : Nat) (hk : g.steps = k + 1) (hwt : w.ty = t) (hw : w.materializeTyped = w) (hres : w.results = [w]) :
    (callMethod cx (n + 13) stdPath [t] (getMethod (immFile p)) (.struct_ (immTy t) [w]) [] false).run.run g =
      (.ok [w],
        { g with steps := k, cells := g.cells.push (.struct_ (immTy t) [w]), types := g.types.push (immTy t) }) := by
  have hT : ∀ g', (evalType cx (n + 11) (newImmEnv (immFile p) t) (.ident "T")).run.run g' = (.ok t, g') :=
    fun g' => evalType_T' cx (n + 9) (newImmEnv (immFile p) t) t g' (by simp [newImmEnv, Env.lookup]) rfl
  have hcv : ∀ g', (convert cx (n + 11) t w).run.run g' = (.ok w, g') := fun g' => by
    have := convert_same cx (n + 10) w g' hw
    rwa [hwt] at this
  unfold callMethod
  simp only [getMethod, Bool.false_eq_true, ite_false, grun_bind, run_pureM]
  rw [show n + 12 = (n + 11).succ from rfl, getSig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [alloc, allocAs_run, Val.ty]
  simp only [List.flatMap_cons, List.flatMap_nil, List.isEmpty_cons, List.isEmpty_nil, Bool.false_eq_true,
    ite_false, ite_true, List.map_nil, List.append_nil, List.length_nil, bne_self_eq_false,
    List.zip_cons_cons, List.zip_nil_right, List.forIn_nil, grun_bind,
    List.mapM_cons, List.mapM_nil, run_pureM, gtryCatch, gget_run, gmodify_run]
  simp only [newImmEnv] at hT
  simp only [hT, grun_bind, List.zip_cons_cons, List.zip_nil_right, List.forIn_cons, List.forIn_nil,
    emptyStr_isEmpty, Bool.not_true, Bool.false_eq_true, ite_false, run_pureM]
  let env1 : Env := ({ pkg := stdPath, file := immFile p, tenv := [("T", t)], targs := [t] } : Env).push.bind "i" g.cells.size
  let g1 : St := { g with cells := g.cells.push (Val.struct_ (immTy t) [w]), types := g.types.push (immTy t), steps := k, defers := [] :: g.defers }
  have hb := get_body h n env1 t w g1 g.cells.size (by rw [Env.lookup_bind _ _ _ _ (by decide)]; simp) (by simp [g1]) hres
  simp only [env1, g1] at hb
  rw [hb]
  simp [hcv, gget_run, gmodify_run, grun_bind, id_pure]
  rfl

/-- `Get`'s type, `T` bound to `t`: `func() t`. -/
theorem evalType_getSig (cx : Ctx) (n : Nat) (t : Ty) (g : St) :
    (evalType cx (n + 3) { pkg := stdPath, file := immFile p, tenv := [("T", t)] } (.funcType getSig)).run.run g =
      (.ok (.func_ [] [t] false), g) := by
  rw [evalType.eq_def]
  simp only [getSig, fieldTypes, List.flatMap_cons, List.flatMap_nil, List.map_nil,
    List.append_nil, List.mapM_nil, grun_bind]
  simp [evalType_T, id_pure]
  rfl

/-- The method value `Get` of `Immutable[t]` with receiver `recv`. -/
def getValue (t : Ty) (cell : Nat) : Val :=
  .func_ (.func_ [] [t] false) (some (.method stdPath "Immutable" "Get" [t] cell))

/-- **`recv.Get`, the method value**: the receiver saved in a new cell. -/
theorem boundMethod_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (recv : Val) (g : St) :
    (boundMethod cx (n + 4) stdPath "Immutable" "Get" [t] recv).run.run g =
      (.ok (getValue t g.cells.size), { g with cells := g.cells.push recv, types := g.types.push recv.ty }) := by
  have hm : methodOf cx stdPath "Immutable" "Get" = some (getMethod (immFile p)) := by
    have h1 := h.pkg; have h2 := h.get
    simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
    simp only [methodOf]
    rw [show toString "Immutable" ++ toString "." ++ toString "Get" = "Immutable.Get" from rfl]
    simp [h1, h2]
  unfold boundMethod
  simp only [grun_bind, alloc, allocAs_run, hm, getMethod, bindTParams, fieldListNames, List.map_cons,
    List.map_nil, List.flatMap_cons, List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil,
    bne_self_eq_false, Bool.false_eq_true, ite_false, run_pureM, List.zip_cons_cons, List.zip_nil_right]
  simp [evalType_getSig, getValue]

/-- **`.Get` of an `Immutable[t]` value**: no field, so the method value (`boundMethod_get`). -/
theorem selectOn_imm_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (w : Val)
    (l : Option Loc) (g : St) :
    (selectOn cx (n + 6) (.struct_ (immTy t) [w]) l "Get").run.run g =
      (.ok (getValue t g.cells.size),
        { g with cells := g.cells.push (Val.struct_ (immTy t) [w]), types := g.types.push (immTy t) }) := by
  unfold selectOn
  simp only [grun_bind, field_imm_get h n t w g]
  simp only [Val.ty, methodSet_imm_get h t, getMethod]
  exact boundMethod_get h (n + 1) t _ g

/-- **The method value `Get` called**, its receiver `Immutable[t]{value: w}` in its cell:
    `Get` runs on it (`callMethod_get`). -/
theorem callValue_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (t : Ty) (w : Val) (g : St)
    (cell : Nat) (hc : g.cells[cell]? = some (.struct_ (immTy t) [w])) :
    (callValue cx (n + 14) (getValue t cell) [] false).run.run g =
      (callMethod cx (n + 13) stdPath [t] (getMethod (immFile p)) (.struct_ (immTy t) [w]) [] false).run.run g := by
  have hm : methodOf cx stdPath "Immutable" "Get" = some (getMethod (immFile p)) := by
    have h1 := h.pkg; have h2 := h.get
    simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
    simp only [methodOf]
    rw [show toString "Immutable" ++ toString "." ++ toString "Get" = "Immutable.Get" from rfl]
    simp [h1, h2]
  unfold callValue
  simp only [getValue, hm, grun_bind, loadCell, gget_run, hc]
  rfl

/-- **`x.Get()`**, `x` no name, its operand an `Immutable[t]{value: w}` (`w` typed, of
    type `t`): `w`, one step, two new cells (the method value's receiver and `Get`'s). -/
theorem evalCall_get {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (x : Expr)
    (hx : ∀ q, x ≠ .ident q) (t : Ty) (w : Val) (l : Option Loc) (g g' : St) (k : Nat) (hk : g'.steps = k + 1)
    (hop : (operand cx (n + 13) env x).run.run g = (.ok (.struct_ (immTy t) [w], l), g'))
    (hwt : w.ty = t) (hw : w.materializeTyped = w) (hres : w.results = [w]) :
    (evalCall cx (n + 16) env (.selector x "Get") [] false).run.run g =
      (.ok [w],
        { g' with
          steps := k
          cells := (g'.cells.push (Val.struct_ (immTy t) [w])).push (Val.struct_ (immTy t) [w])
          types := (g'.types.push (immTy t)).push (immTy t) }) := by
  have hty : (typeOf? cx (n + 15) env (.selector x "Get")).run.run g = (.ok none, g) := by
    unfold typeOf?
    cases x <;> first | (exact absurd rfl (hx _)) | rfl
  have hdf : (declaredFunc? cx (n + 15) env (.selector x "Get")).run.run g = (.ok none, g) := by
    unfold declaredFunc?
    cases x <;> first | (exact absurd rfl (hx _)) | rfl
  have hred : (evalCall cx (n + 16) env (.selector x "Get") [] false).run.run g =
      (do let fv ← evalExpr cx (n + 15) env (.selector x "Get")
          let vs ← evalArgs cx (n + 15) env []
          callValue cx (n + 15) fv vs false).run.run g := by
    rw [evalCall.eq_2]
    simp only [grun_bind, hty]
    cases x <;> (try exact absurd rfl (hx _)) <;> (simp only []; rw [grun_bind, hdf]; simp only [grun_bind])
  have hsel : ∀ g0, (selector cx (n + 14) env x "Get").run.run g0 =
      (do let (v, l) ← operand cx (n + 13) env x
          selectOn cx (n + 13) v l "Get").run.run g0 := fun g0 => by
    unfold selector
    cases x <;> (try exact absurd rfl (hx _)) <;> rfl
  rw [hred, grun_bind, evalExpr.eq_def]
  simp only
  rw [hsel, grun_bind, hop]
  simp only
  rw [selectOn_imm_get h (n + 7) t w l g']
  simp only [grun_bind, evalArgs_nil]
  rw [callValue_get h (n + 1) t w _ g'.cells.size (by simp)]
  exact callMethod_get h (n + 1) t w _ k hk hwt hw hres

/-! ### A `val` field's type, written in `main` -/

/-- `std.Immutable[T]` as the lowering writes a `val` field's type, `T` the type expression `te`. -/
def immSelE (te : Expr) : Expr := .index (.selector (.ident "std") "Immutable") [te]

/-- `std.Immutable[te]`, `te` a type expression of type `t` there. -/
theorem evalType_immSelT {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (te : Expr) (t : Ty)
    (g : St) (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hk : (evalType cx (n + 2) env te).run.run g = (.ok t, g)) :
    (evalType cx (n + 4) env (immSelE te)).run.run g = (.ok (immTy t), g) := by
  have h1 := h.pkg; have h3 := h.imm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h3
  unfold evalType
  rw [show n + 3 = (n + 2) + 1 from rfl, typeOf?.eq_def]
  simp only [immSelE]
  simp [hq, himp, h1, h3, immSpec, immTps, hk, immTy]
  rfl

/-- **`std.Immutable[k]`** in a file importing `std` (no local `std`), `k` a base kind
    whose name nothing shadows there: `std.Immutable[t]` of `k`'s type `t`. -/
theorem evalType_immSel {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (env : Env) (k : Kind)
    (hb : k.base = true) (g : St) (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hl : env.lookup (kindName k) = none) (ht : env.tenv = []) (ho : nameOwner cx env (kindName k) = none) :
    (evalType cx (n + 4) env (immSelE (.ident (kindName k)))).run.run g = (.ok (immTy (kindTy k)), g) :=
  evalType_immSelT h n env _ _ g hq himp (evalType_kind cx n env k g hb hl ht ho)

/-! ### A struct `main` declares -/

/-- A field's type expression as the lowering writes it: a `var` field its kind's type
    name, a `val` field `std.Immutable[T]`. -/
def fieldTyE (m : Bool) (k : Kind) : Expr :=
  if m then .ident (kindName k) else immSelE (.ident (kindName k))

/-- A field's Go type. -/
def fieldTy (m : Bool) (k : Kind) : Ty := if m then kindTy k else immTy (kindTy k)

/-- The field list of `type S struct {..}` for fields `fs`, one name per field. -/
def Fields.specs : Fields → List Field
  | .nil => []
  | .cons x m k r => .mk [x] (fieldTyE m k) :: r.specs

/-- The fields' names and Go types. -/
def Fields.tys : Fields → List (String × Ty)
  | .nil => []
  | .cons x m k r => (x, fieldTy m k) :: r.tys

/-- Every field of a base kind (4a: a struct field of a struct kind is deferred). -/
def Fields.base : Fields → Bool
  | .nil => true
  | .cons _ _ k r => k.base && r.base

/-- The environment of `main`'s file `fi`, where its type declarations are evaluated. -/
def mainEnv (fi : Nat) : Env := { pkg := "main", file := fi }

/-- A sealed type's slots as fields: each a `val` field of its kind. -/
def slotFields : List (String × BKind) → Fields
  | [] => .nil
  | (x, b) :: l => .cons x false b.kind (slotFields l)

/-- The field list of `type T struct {..}` for a sealed type of cases `cs`, as the
    transformer writes it: each slot `F std.Immutable[K]`, then `_variant uint8`. -/
def sealedSpecs (cs : Cases) : List Field :=
  (slotFields (slotsOf cs)).specs ++ [.mk ["_variant"] (.ident "uint8")]

/-- The Go struct's fields' names and types, of a sealed type of cases `cs`. -/
def sealedTys (cs : Cases) : List (String × Ty) :=
  (slotFields (slotsOf cs)).tys ++ [("_variant", .int .uint8)]

/-- A kind whose type name `main` (`pm`) resolves: a base kind, or a struct or sealed type
    `main` declares as the lowering writes it (a struct's fields' own types are the
    struct's `StructOK`'s). -/
def KindDecl (pm : PkgCtx) : Kind → Prop
  | .struct_ P fs => isLocalTypeName P = false ∧
      ∃ fi, pm.objs.get? P = some (.type fi (.mk P [] false (.structType fs.specs)))
  | .sealed_ T cs => isLocalTypeName T = false ∧
      ∃ fi, pm.objs.get? T = some (.type fi (.mk T [] false (.structType (sealedSpecs cs))))
  | _ => True

/-- `KindDecl` of each field's kind. -/
def Fields.decl (pm : PkgCtx) : Fields → Prop
  | .nil => True
  | .cons _ _ k r => KindDecl pm k ∧ r.decl pm

/-- **File `fi` of package `main` (`pm`), where the lowering declares its types**: it
    imports `std`, and `main` declares none of `int`, `bool`, `string`. -/
structure MainOK (cx : Ctx) (pm : PkgCtx) (fi : Nat) : Prop where
  pkg : cx.pkgs.get? "main" = some pm
  imp : importOf cx (mainEnv fi) "std" = some stdPath
  names : ∀ x ∈ ["int", "bool", "string"], pm.objs.contains x = false

/-- **`main` declares struct `S` with fields `fs`**, as the lowering writes it: in file
    `fi` of package `main` (`pm`, `MainOK`), no generic parameters, each field's kind one
    `main` resolves. -/
structure StructOK (cx : Ctx) (pm : PkgCtx) (fi : Nat) (S : String) (fs : Fields) : Prop extends MainOK cx pm fi where
  decl : pm.objs.get? S = some (.type fi (.mk S [] false (.structType fs.specs)))
  local_ : isLocalTypeName S = false
  fields : fs.decl pm

/-- **`main` declares sealed type `T` of cases `cs`** as the transformer writes it: in file
    `fi` of `main` (`MainOK`), `type T struct { slots; _variant uint8 }`, no generic
    parameters, and `main` declares no `uint8`. -/
structure SealedOK (cx : Ctx) (pm : PkgCtx) (fi : Nat) (T : String) (cs : Cases) : Prop extends MainOK cx pm fi where
  decl : pm.objs.get? T = some (.type fi (.mk T [] false (.structType (sealedSpecs cs))))
  local_ : isLocalTypeName T = false
  u8 : pm.objs.contains "uint8" = false

/-- A base kind's name is one of `int`, `bool`, `string`. -/
theorem kindName_mem {k : Kind} (hb : k.base = true) : kindName k ∈ ["int", "bool", "string"] := by
  cases k <;> simp_all [Kind.base, kindName]

/-- `main` declares no base kind's name, so `nameOwner` finds none. -/
theorem nameOwner_main {cx : Ctx} {pm : PkgCtx} {fi : Nat}
    (h : MainOK cx pm fi) {k : Kind} (hb : k.base = true) :
    nameOwner cx (mainEnv fi) (kindName k) = none := by
  have hn := h.names _ (kindName_mem hb)
  have hp := h.pkg
  have he : exported (kindName k) = false := by
    cases k <;> simp [Kind.base] at hb <;> rfl
  unfold nameOwner
  simp only [mainEnv, hp, hn, he, Bool.false_eq_true, ite_false, Bool.not_false, ite_true]

/-- **A type name `main` declares** (`pm` its package), in an environment of `main` with no
    local of that name and no generic parameter: `main.P`. -/
theorem evalType_declMain {cx : Ctx} {pm : PkgCtx} {P : String} {fi : Nat} {te : Expr}
    (hpm : cx.pkgs.get? "main" = some pm) (hd : pm.objs.get? P = some (.type fi (.mk P [] false te)))
    (n : Nat) (env : Env) (hp : env.pkg = "main") (hl : env.lookup P = none) (ht : env.tenv = []) (g : St) :
    (evalType cx (n + 2) env (.ident P)).run.run g = (.ok (.named "main" P []), g) := by
  simp only [Std.HashMap.get?_eq_getElem?] at hpm hd
  have ho : nameOwner cx env P = some "main" := by
    unfold nameOwner; rw [hp]
    simp [hpm, Std.HashMap.contains_eq_isSome_getElem?, hd]
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [hl, ht, ho, hpm, hd]
  rfl

/-- A kind `main` resolves, named in `main`'s file: its type. -/
theorem evalType_kindDecl {cx : Ctx} {pm : PkgCtx} {fi : Nat}
    (h : MainOK cx pm fi) (n : Nat) (k : Kind) (hk : KindDecl pm k) (g : St) :
    (evalType cx (n + 2) (mainEnv fi) (.ident (kindName k))).run.run g = (.ok (kindTy k), g) := by
  have hl : (mainEnv fi).lookup (kindName k) = none := by simp [mainEnv, Env.lookup]
  cases k with
  | struct_ P fs' =>
    obtain ⟨-, fi', hd⟩ := hk
    exact evalType_declMain h.pkg hd n (mainEnv fi) rfl hl rfl g
  | sealed_ T cs =>
    obtain ⟨-, fi', hd⟩ := hk
    exact evalType_declMain h.pkg hd n (mainEnv fi) rfl hl rfl g
  | _ => exact evalType_kind cx n (mainEnv fi) _ g rfl hl rfl (nameOwner_main h rfl)

/-- A field's type expression in `main`'s file: its Go type. -/
theorem evalType_fieldTyE {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat}
    (h : MainOK cx pm fi) (n : Nat) (m : Bool) (k : Kind) (hk : KindDecl pm k)
    (g : St) :
    (evalType cx (n + 4) (mainEnv fi) (fieldTyE m k)).run.run g = (.ok (fieldTy m k), g) := by
  cases m
  · exact evalType_immSelT hs n (mainEnv fi) _ _ g (by simp [mainEnv, Env.lookup]) h.imp
      (evalType_kindDecl h n k hk g)
  · simpa [fieldTyE, fieldTy] using evalType_kindDecl h (n + 2) k hk g

/-- The field types of `fs`, evaluated in `main`'s file, in order. -/
theorem evalType_specs {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat}
    (h : MainOK cx pm fi) (n : Nat) :
    ∀ fs : Fields, fs.decl pm → ∀ g : St,
      ((fieldTypes fs.specs).mapM (evalType cx (n + 4) (mainEnv fi))).run.run g =
        (.ok (fs.tys.map (·.2)), g)
  | .nil, _, g => rfl
  | .cons x m k r, hb, g => by
    simp only [Fields.decl] at hb
    simp only [Fields.specs, Fields.tys, fieldTypes, List.flatMap_cons, List.isEmpty_cons,
      Bool.false_eq_true, ite_false, List.map_cons, List.map_nil, List.cons_append, List.nil_append,
      List.mapM_cons] at *
    rw [grun_bind, evalType_fieldTyE hs h n m k hb.1 g]
    simp only [grun_bind]
    have ih := evalType_specs hs h n r hb.2 g
    simp only [fieldTypes] at ih
    rw [ih]
    rfl

theorem specs_names : ∀ fs : Fields, fieldNames fs.specs = fs.tys.map (·.1)
  | .nil => rfl
  | .cons x m k r => by
    simp only [Fields.specs, Fields.tys, fieldNames, List.flatMap_cons, List.map_cons] at *
    rw [← specs_names r]; rfl

/-- A `for` loop whose body continues at once for every element. -/
theorem forIn_skip {β : Type} : ∀ (l : List β) (f : β → PUnit → GM (ForInStep PUnit)),
    (∀ x ∈ l, f x () = pure (.yield ())) → forIn l () f = pure ()
  | [], _, _ => rfl
  | x :: l, f, hf => by
    rw [List.forIn_cons, hf x (by simp)]
    simp only [pure_bind]
    exact forIn_skip l f (fun y hy => hf y (by simp [hy]))

/-- No field of `fs.specs` is embedded. -/
theorem specs_not_embedded : ∀ (fs : Fields) b, b ∈ fs.specs.flatMap (fun
    | Field.mk ns _ => if ns.isEmpty = true then [true] else ns.map fun _ => false) → b = false
  | .nil, _, hb => by simp [Fields.specs] at hb
  | .cons x m k r, b, hb => by
    simp only [Fields.specs, List.flatMap_cons, List.mem_append] at hb
    rcases hb with hb | hb
    · simpa using hb
    · exact specs_not_embedded r b hb

/-- **`main`'s `struct {..}` of fields `fs`**: the struct type of their names and types. -/
theorem evalType_structMain {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (g : St) :
    (evalType cx (n + 5) (mainEnv fi) (.structType fs.specs)).run.run g = (.ok (.struct_ fs.tys), g) := by
  rw [evalType.eq_2]
  simp only [grun_bind, evalType_specs hs h.toMainOK n fs h.fields g]
  rw [forIn_skip]
  · have hz : ∀ l : List (String × Ty), (l.map (·.1)).zip (l.map (·.2)) = l := by
      intro l; induction l <;> simp_all
    simp [specs_names, hz]; rfl
  · intro x hx
    have := specs_not_embedded fs x.1 (List.of_mem_zip hx).1
    simp [this]

/-- **The underlying type of `main.S`** is `struct {..}` of `fs`'s names and types. -/
theorem underlying_main {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (g : St) :
    (underlying cx (n + 7) (.named "main" S [])).run.run g = (.ok (.struct_ fs.tys), g) := by
  have h1 := h.pkg; have h2 := h.decl
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hc : cx.pkgs.contains "main" = true := by
    simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  rw [underlying.eq_2]
  simp [h.local_, hc, pkgCtx, h1, h2, bindTParams, fieldListNames]
  have he := evalType_structMain hs h (n + 1) g
  simp only [mainEnv, show n + 1 + 5 = n + 6 from rfl] at he
  rw [grun_bind, he]
  simp only []
  rw [underlying.eq_def]
  rfl

/-! ### A sealed type `main` declares -/

theorem slotFields_decl (pm : PkgCtx) : ∀ l : List (String × BKind), (slotFields l).decl pm
  | [] => trivial
  | (_, b) :: l => ⟨by cases b <;> trivial, slotFields_decl pm l⟩

/-- `uint8` in `main`'s file, which declares no `uint8`: Go's `uint8`. -/
theorem evalType_uint8 {cx : Ctx} {pm : PkgCtx} {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (n fi' : Nat) (g : St) :
    (evalType cx (n + 2) (mainEnv fi') (.ident "uint8")).run.run g = (.ok (.int .uint8), g) := by
  have hl : (mainEnv fi').lookup "uint8" = none := by simp [mainEnv, Env.lookup]
  have ho : nameOwner cx (mainEnv fi') "uint8" = none := by
    have he : exported "uint8" = false := rfl
    unfold nameOwner
    simp only [mainEnv, h.pkg, h.u8, he, Bool.false_eq_true, ite_false, Bool.not_false, ite_true]
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp only [hl, ho]
  simp [universeType?, IntKind.ofName?, mainEnv]
  rfl

/-- A sealed type's field types, evaluated in `main`'s file: its slots', then `uint8`. -/
theorem evalType_sealedSpecs {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String}
    {cs : Cases} (h : SealedOK cx pm fi T cs) (n : Nat) (g : St) :
    ((fieldTypes (sealedSpecs cs)).mapM (evalType cx (n + 4) (mainEnv fi))).run.run g =
      (.ok ((sealedTys cs).map (·.2)), g) := by
  have h1 := evalType_specs hs h.toMainOK n (slotFields (slotsOf cs)) (slotFields_decl pm _) g
  simp only [sealedSpecs, sealedTys, fieldTypes, List.flatMap_append, List.mapM_append,
    List.map_append] at h1 ⊢
  rw [grun_bind, h1]
  simp only [List.flatMap_cons, List.flatMap_nil, List.isEmpty_cons, Bool.false_eq_true, ite_false,
    List.map_cons, List.map_nil, List.append_nil, List.mapM_cons, List.mapM_nil, grun_bind,
    evalType_uint8 h (n + 2) fi g]
  rfl

theorem sealedSpecs_names (cs : Cases) : fieldNames (sealedSpecs cs) = (sealedTys cs).map (·.1) := by
  simp only [sealedSpecs, sealedTys, fieldNames, List.flatMap_append, List.map_append]
  rw [← fieldNames, specs_names]; rfl

theorem sealedSpecs_not_embedded (cs : Cases) : ∀ b, b ∈ (sealedSpecs cs).flatMap (fun
    | Field.mk ns _ => if ns.isEmpty = true then [true] else ns.map fun _ => false) → b = false := by
  intro b hb
  simp only [sealedSpecs, List.flatMap_append, List.mem_append] at hb
  rcases hb with hb | hb
  · exact specs_not_embedded _ b hb
  · simpa using hb

/-- **`main`'s `struct {..}` of a sealed type**: its slots, then `_variant uint8`. -/
theorem evalType_sealedStruct {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String}
    {cs : Cases} (h : SealedOK cx pm fi T cs) (n : Nat) (g : St) :
    (evalType cx (n + 5) (mainEnv fi) (.structType (sealedSpecs cs))).run.run g =
      (.ok (.struct_ (sealedTys cs)), g) := by
  rw [evalType.eq_2]
  simp only [grun_bind, evalType_sealedSpecs hs h n g]
  rw [forIn_skip]
  · have hz : ∀ l : List (String × Ty), (l.map (·.1)).zip (l.map (·.2)) = l := by
      intro l; induction l <;> simp_all
    simp [sealedSpecs_names, hz]; rfl
  · intro x hx
    have := sealedSpecs_not_embedded cs x.1 (List.of_mem_zip hx).1
    simp [this]

/-- **The underlying type of a sealed `main.T`**: `struct {..}` of its slots and `_variant`. -/
theorem underlying_sealed {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {T : String}
    {cs : Cases} (h : SealedOK cx pm fi T cs) (n : Nat) (g : St) :
    (underlying cx (n + 7) (.named "main" T [])).run.run g = (.ok (.struct_ (sealedTys cs)), g) := by
  have h1 := h.pkg; have h2 := h.decl
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have hc : cx.pkgs.contains "main" = true := by
    simp [Std.HashMap.contains_eq_isSome_getElem?, h1]
  rw [underlying.eq_2]
  simp [h.local_, hc, pkgCtx, h1, h2, bindTParams, fieldListNames]
  have he := evalType_sealedStruct hs h (n + 1) g
  simp only [mainEnv, show n + 1 + 5 = n + 6 from rfl] at he
  rw [grun_bind, he]
  simp only []
  rw [underlying.eq_def]
  rfl

/-- **Field `F` of a value of `main.S`**: the value at `F`'s index in `fs`. -/
theorem field_main {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (ws : List Val) (F : String) (i : Nat)
    (hi : fs.tys.findIdx? (·.1 == F) = some i) (g : St) :
    (field? cx (n + 8) (.struct_ (.named "main" S []) ws) F).run.run g =
      (.ok ((ws[i]?).map fun f => (f, i, (fs.tys[i]?.map (·.2)).getD f.ty)), g) := by
  rw [field?.eq_2]
  simp only [grun_bind, underlying_main hs h n g, hi]
  rfl

/-- **`x.F`, `x` a local holding a value of `main.S`** (`ws`, no poison): the field's value
    `w`, addressable in `x`'s cell. No step, no new cell. -/
theorem operand_selMain {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (x F : String) (cell i : Nat)
    (ws : List Val) (w : Val) (g : St) (hl : env.lookup x = some cell)
    (hc : g.cells[cell]? = some (.struct_ (.named "main" S []) ws))
    (hi : fs.tys.findIdx? (·.1 == F) = some i) (hw : ws[i]? = some w) :
    (operand cx (n + 10) env (.selector (.ident x) F)).run.run g = (.ok (w, some ⟨cell, [i]⟩), g) := by
  rw [show n + 10 = (n + 9) + 1 from rfl, operand.eq_def]
  simp only [hl, Option.isNone_some, Bool.false_eq_true, ite_false]
  rw [grun_bind, show n + 9 = (n + 8) + 1 from rfl, operand.eq_def]
  simp only [hl, grun_bind, loadCell, gget_run, hc]
  have hf := field_main hs h (n + 1) ws F i hi g
  simp only [show n + 1 + 8 = n + 8 + 1 from rfl, hw, Option.map_some] at hf
  simp only [ExceptT.run_pure, StateT.run_pure]
  simp only [id_pure]
  rw [grun_bind, hf]
  rfl

/-- `F: e` for each field `F` of `fs` and its element `e`, in field order. -/
def ctorElts (fs : Fields) (es : List Expr) : List Expr :=
  (fs.tys.zip es).map fun (xt, e) => .keyValue (.ident xt.1) e

/-- Each element `e`, evaluated and converted to type `t`. -/
def evalConv (cx : Ctx) (m : Nat) (env : Env) (xs : List ((String × Ty) × Expr)) : GM (List Val) :=
  xs.mapM fun (xt, e) => do convert cx m xt.2 (← evalExpr cx m env e)

/-- **A keyed struct literal's loop**, its keys the fields from `j` on in order: each
    element evaluated and converted in turn, stored at its field's index. -/
theorem forIn_ctor (cx : Ctx) (m : Nat) (env : Env) (L : List (String × Ty))
    (body : Expr → List Val × Nat → GM (ForInStep (List Val × Nat)))
    (hb : ∀ j x t e vals, L[j]? = some (x, t) → body (.keyValue (.ident x) e) (vals, j) =
      (do let v ← evalExpr cx m env e; let u ← convert cx m t v; pure (.yield (vals.set j u, j + 1)))) :
    ∀ (sfx : List (String × Ty)) (es : List Expr) (pre zs : List Val), L.drop pre.length = sfx →
      zs.length = sfx.length → es.length = sfx.length →
      forIn ((sfx.zip es).map fun (xt, e) => Expr.keyValue (.ident xt.1) e) (pre ++ zs, pre.length) body =
        (do let us ← evalConv cx m env (sfx.zip es); pure (pre ++ us, pre.length + sfx.length))
  | [], es, pre, zs, _, hz, _ => by
    simp at hz; subst hz; simp [evalConv]
  | (x, t) :: sfx, e :: es, pre, z :: zs, hd, hz, he => by
    have hj : L[pre.length]? = some (x, t) := by
      rw [← List.head?_drop, hd]; rfl
    simp only [List.zip_cons_cons, List.map_cons, List.forIn_cons, hb _ x t e _ hj, evalConv,
      List.mapM_cons, bind_assoc, pure_bind]
    refine bind_congr fun v => bind_congr fun u => ?_
    have hset : (pre ++ z :: zs).set pre.length u = (pre ++ [u]) ++ zs := by simp
    have ih := forIn_ctor cx m env L body hb sfx es (pre ++ [u]) zs
      (by rw [List.length_append, List.length_singleton, ← List.drop_drop, hd]; rfl)
      (by simpa using hz) (by simpa using he)
    simp only [List.length_append, List.length_singleton] at ih
    simp only [hset, ih, evalConv]
    refine bind_congr fun us => ?_
    simp [Nat.add_assoc, Nat.add_comm 1]
  | (_, _) :: _, [], _, _, _, _, he => by simp at he
  | (_, _) :: _, _ :: _, _, [], _, hz, _ => by simp at hz

/-- `forIn_ctor` from the first field. -/
theorem forIn_ctor0 (cx : Ctx) (m : Nat) (env : Env) (L : List (String × Ty))
    (body : Expr → List Val × Nat → GM (ForInStep (List Val × Nat)))
    (hb : ∀ j x t e vals, L[j]? = some (x, t) → body (.keyValue (.ident x) e) (vals, j) =
      (do let v ← evalExpr cx m env e; let u ← convert cx m t v; pure (.yield (vals.set j u, j + 1))))
    (es : List Expr) (zs : List Val) (hz : zs.length = L.length) (he : es.length = L.length) :
    forIn ((L.zip es).map fun (xt, e) => Expr.keyValue (.ident xt.1) e) (zs, 0) body =
      (do let us ← evalConv cx m env (L.zip es); pure (us, L.length)) := by
  simpa using forIn_ctor cx m env L body hb L es [] zs rfl hz he

/-- A field's zero value. -/
def zeroF (m : Bool) (k : Kind) : Val := if m then zeroOf k else .struct_ (immTy (kindTy k)) [zeroOf k]

/-- A field's zero value, given its kind's at one step less (a `val` field) and at the
    same depth (a `var` one). -/
theorem zero_fieldTy {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (n : Nat) (m : Bool) (k : Kind)
    (hz : ∀ g, (zero cx (n + 5) (kindTy k)).run.run g = (.ok (zeroOf k), g))
    (hz' : ∀ g, (zero cx (n + 6) (kindTy k)).run.run g = (.ok (zeroOf k), g)) (g : St) :
    (zero cx (n + 6) (fieldTy m k)).run.run g = (.ok (zeroF m k), g) := by
  cases m
  · simp only [fieldTy, zeroF, Bool.false_eq_true, ite_false]
    rw [zero.eq_2]
    simp only [grun_bind, underlying_imm hs (n + 1) (kindTy k) g]
    simp only [List.mapM_cons, List.mapM_nil, grun_bind, hz g]
    rfl
  · simpa [fieldTy, zeroF] using hz' g

mutual
/-- How deep a kind nests structs: `0` for a base kind. -/
def Kind.depth : Kind → Nat
  | .struct_ _ fs => fs.depth + 1
  | .sealed_ .. => 1
  | _ => 0
/-- The deepest field's `Kind.depth`. -/
def Fields.depth : Fields → Nat
  | .nil => 0
  | .cons _ _ k r => max k.depth r.depth
end

mutual
/-- **A kind the lowering gives a value**: `int`, `bool`, `string`, or a struct `main`
    declares as the lowering writes it, its field names distinct and its fields' kinds
    such kinds. -/
def KindOK (cx : Ctx) : Kind → Prop
  | .struct_ S fs => (∃ pm fi, StructOK cx pm fi S fs) ∧ (fs.tys.map (·.1)).Nodup ∧ FieldsOK cx fs
  | .sealed_ T cs => (∃ pm fi, SealedOK cx pm fi T cs) ∧ ((sealedTys cs).map (·.1)).Nodup
  | _ => True
/-- `KindOK` of each field's kind. -/
def FieldsOK (cx : Ctx) : Fields → Prop
  | .nil => True
  | .cons _ _ k r => KindOK cx k ∧ FieldsOK cx r
end

/-- The zero values of a sealed type's slots: `Immutable[K]{value: zero}` each. -/
theorem zero_slotTys {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (n : Nat) :
    ∀ (l : List (String × BKind)) (g : St), ((slotFields l).tys.mapM fun x => zero cx (n + 6) x.2).run.run g =
      (.ok (l.map fun xb => slotGo [] [] xb.1 xb.2), g)
  | [], g => rfl
  | (x, b) :: l, g => by
    simp only [slotFields, Fields.tys, List.mapM_cons, grun_bind]
    rw [zero_fieldTy hs n false b.kind (fun g => zero_base cx (n + 3) _ (by cases b <;> rfl) g)
      (fun g => zero_base cx (n + 4) _ (by cases b <;> rfl) g) g]
    simp only []
    rw [zero_slotTys hs n l g]
    simp [zeroF, slotGo, zeroOf_bkind]
    rfl

/-- The zero value of `uint8`. -/
theorem zero_uint8 (cx : Ctx) (n : Nat) (g : St) :
    (zero cx (n + 2) (.int .uint8)).run.run g = (.ok (.int (.int .uint8) 0), g) := by
  rw [zero.eq_2]; simp only [grun_bind]; unfold underlying; rfl

/-- **A sealed type's zero value**: every slot zero, `_variant` `0`. -/
theorem zero_sealedTys {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (n : Nat) (cs : Cases) (g : St) :
    ((sealedTys cs).mapM fun x => zero cx (n + 6) x.2).run.run g = (.ok (sealedWs cs [] [] 0), g) := by
  simp only [sealedTys, List.mapM_append, grun_bind, zero_slotTys hs n _ g]
  simp only [List.mapM_cons, List.mapM_nil, grun_bind, zero_uint8 cx (n + 4) g]
  rfl

mutual
/-- **The zero value of a kind's type**, with fuel for its nesting: no step. -/
theorem zero_kind {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) : ∀ (k : Kind), KindOK cx k → ∀ (n : Nat) (g : St),
    (zero cx (n + 2 + 8 * k.depth) (kindTy k)).run.run g = (.ok (zeroOf k), g)
  | .struct_ S fs, hk, n, g => by
    obtain ⟨⟨pm, fi, h⟩, -, hf⟩ := hk
    have e : n + 2 + 8 * (Kind.struct_ S fs).depth = (n + 2 + 8 * fs.depth) + 8 := by
      simp only [Kind.depth]; omega
    rw [e, zero.eq_2]
    simp only [kindTy, grun_bind, underlying_main hs h (n + 2 + 8 * fs.depth) g]
    rw [show n + 2 + 8 * fs.depth + 7 = (n + 3) + 6 + 8 * fs.depth by omega, zero_fieldsK hs fs hf (n + 3) g]
    rfl
  | .sealed_ T cs, hk, n, g => by
    obtain ⟨⟨pm, fi, h⟩, -⟩ := hk
    rw [show n + 2 + 8 * (Kind.sealed_ T cs).depth = (n + 2) + 7 + 1 by simp only [Kind.depth], zero.eq_2]
    simp only [kindTy, grun_bind, underlying_sealed hs h (n + 2) g]
    rw [show n + 2 + 7 = (n + 3) + 6 by omega, zero_sealedTys hs (n + 3) cs g]
    rfl
  | .int, _, n, g => by simpa [Kind.depth] using zero_base cx n .int rfl g
  | .bool, _, n, g => by simpa [Kind.depth] using zero_base cx n .bool rfl g
  | .str, _, n, g => by simpa [Kind.depth] using zero_base cx n .str rfl g
/-- The zero values of a struct's fields, one each, with fuel for their nesting; no step. -/
theorem zero_fieldsK {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) : ∀ (fs : Fields), FieldsOK cx fs →
    ∀ (n : Nat) (g : St), (fs.tys.mapM fun x => zero cx (n + 6 + 8 * fs.depth) x.2).run.run g = (.ok (zerosOf fs), g)
  | .nil, _, _, _ => rfl
  | .cons x m k r, hf, n, g => by
    obtain ⟨hk, hr⟩ := hf
    have hd1 : k.depth ≤ (Fields.cons x m k r).depth := by simp only [Fields.depth]; omega
    have hd2 : r.depth ≤ (Fields.cons x m k r).depth := by simp only [Fields.depth]; omega
    generalize (Fields.cons x m k r).depth = D at hd1 hd2 ⊢
    have hzk : ∀ a g, (zero cx (a + 2 + 8 * D) (kindTy k)).run.run g = (.ok (zeroOf k), g) := by
      intro a g
      rw [show a + 2 + 8 * D = (a + 8 * (D - k.depth)) + 2 + 8 * k.depth by
        have := Nat.mul_le_mul_left 8 hd1; omega]
      exact zero_kind hs k hk _ g
    simp only [Fields.tys, List.mapM_cons, grun_bind]
    rw [show n + 6 + 8 * D = (n + 8 * D) + 6 by omega]
    rw [zero_fieldTy hs (n + 8 * D) m k
      (fun g => by rw [show n + 8 * D + 5 = (n + 3) + 2 + 8 * D by omega]; exact hzk _ g)
      (fun g => by rw [show n + 8 * D + 6 = (n + 4) + 2 + 8 * D by omega]; exact hzk _ g) g]
    simp only []
    rw [show n + 8 * D + 6 = (n + 8 * (D - r.depth)) + 6 + 8 * r.depth by
      have := Nat.mul_le_mul_left 8 hd2; omega]
    rw [zero_fieldsK hs r hr _ g]
    rfl
end

/-- **`std.NewImmutable(w)` called, `w` a value of `main.S`** (a struct `main` declares,
    nested at most `n / 8` deep): one step, a new cell of type `main.S` holding `w`, and the
    result `Immutable[main.S]{value: w}`. -/
theorem callValue_newImm_struct {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (ft : Ty) {S : String}
    {fs : Fields} (hk : KindOK cx (.struct_ S fs)) (hd : 8 * (Kind.struct_ S fs).depth ≤ n)
    (ws : List Val) (g : St) (j : Nat) (hj : g.steps = j + 1) :
    (callValue cx (n + 11) (newImmFn ft) [.struct_ (.named "main" S []) ws] false).run.run g =
      (.ok [.struct_ (immTy (.named "main" S [])) [.struct_ (.named "main" S []) ws]],
        { g with
          steps := j
          cells := g.cells.push (.struct_ (.named "main" S []) ws)
          types := g.types.push (.named "main" S []) }) := by
  rw [callValue_newImm h n ft (.named "main" S []) _ g (inferTArgs_newImm_typed _ _ _ rfl g)]
  refine callBody_newImm h n _ _ _ (zeroOf (.struct_ S fs)) g j hj
    (fun g' => convert_same cx (n + 8) _ g' rfl) rfl rfl (fun _ h => by cases h) (fun g' => ?_)
  have := zero_kind h _ hk (n + 2 - 8 * (Kind.struct_ S fs).depth) g'
  rwa [show n + 2 - 8 * (Kind.struct_ S fs).depth + 2 + 8 * (Kind.struct_ S fs).depth = n + 4 by omega] at this

/-- **`std.NewImmutable(w)` called, `w` a value of a sealed `main.T`**: as for a struct. -/
theorem callValue_newImm_sealed {cx : Ctx} {p : PkgCtx} (h : StdOK cx p) (n : Nat) (ft : Ty) {T : String}
    {cs : Cases} (hk : KindOK cx (.sealed_ T cs)) (hd : 8 * (Kind.sealed_ T cs).depth ≤ n)
    (ws : List Val) (g : St) (j : Nat) (hj : g.steps = j + 1) :
    (callValue cx (n + 11) (newImmFn ft) [.struct_ (.named "main" T []) ws] false).run.run g =
      (.ok [.struct_ (immTy (.named "main" T [])) [.struct_ (.named "main" T []) ws]],
        { g with
          steps := j
          cells := g.cells.push (.struct_ (.named "main" T []) ws)
          types := g.types.push (.named "main" T []) }) := by
  rw [callValue_newImm h n ft (.named "main" T []) _ g (inferTArgs_newImm_typed _ _ _ rfl g)]
  refine callBody_newImm h n _ _ _ (zeroOf (.sealed_ T cs)) g j hj
    (fun g' => convert_same cx (n + 8) _ g' rfl) rfl rfl (fun _ h => by cases h) (fun g' => ?_)
  have := zero_kind h _ hk (n + 2 - 8 * (Kind.sealed_ T cs).depth) g'
  rwa [show n + 2 - 8 * (Kind.sealed_ T cs).depth + 2 + 8 * (Kind.sealed_ T cs).depth = n + 4 by omega] at this

theorem zerosOf_length : ∀ fs : Fields, (zerosOf fs).length = fs.tys.length
  | .nil => rfl
  | .cons _ _ _ r => by simp [zerosOf, Fields.tys, zerosOf_length r]

/-- In a list of distinct names, the index of the `j`-th name is `j`. -/
theorem findIdx_nodup : ∀ (L : List (String × Ty)), (L.map (·.1)).Nodup → ∀ j x t,
    L[j]? = some (x, t) → L.findIdx? (·.1 == x) = some j
  | [], _, _, _, _, hj => by simp at hj
  | (y, u) :: L, hn, j, x, t, hj => by
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hn
    cases j with
    | zero =>
      simp at hj; obtain ⟨rfl, rfl⟩ := hj; simp [List.findIdx?_cons]
    | succ j =>
      simp only [List.getElem?_cons_succ] at hj
      have hne : (y == x) = false := by
        simp only [beq_eq_false_iff_ne]; rintro rfl
        exact hn.1 ⟨(y, t), List.mem_of_getElem? hj, rfl⟩
      rw [List.findIdx?_cons]
      simp [hne, findIdx_nodup L hn.2 j x t hj]

/-- **`S{F1: e1, ..}` of `main`'s struct `S`, keyed in field order** (distinct field
    names): each element evaluated and converted to its field's type in turn. -/
theorem composite_main {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (hn : (fs.tys.map (·.1)).Nodup) (hf : FieldsOK cx fs)
    (n : Nat) (hd : 8 * fs.depth ≤ n) (env : Env)
    (es : List Expr) (hl : es.length = fs.tys.length) (g : St) :
    (composite cx (n + 8) env (.named "main" S []) (ctorElts fs es)).run.run g =
      (do let us ← evalConv cx (n + 7) env (fs.tys.zip es); pure (Val.struct_ (.named "main" S []) us)).run.run g := by
  have hz : (fs.tys.mapM fun x => zero cx (n + 1 + 6) x.2).run.run g = (.ok (zerosOf fs), g) := by
    rw [show n + 1 + 6 = (n + 1 - 8 * fs.depth) + 6 + 8 * fs.depth by omega]
    exact zero_fieldsK hs fs hf _ g
  rw [composite.eq_def]
  simp only [grun_bind, underlying_main hs h n g, hz]
  simp only [ctorElts]
  rw [forIn_ctor0 cx (n + 7) env fs.tys _ ?_ es (zerosOf fs) (zerosOf_length fs) hl]
  · simp only [grun_bind]
    rcases (evalConv cx (n + 7) env (fs.tys.zip es)).run.run g with ⟨_ | us, g'⟩ <;> rfl
  · intro j x t e vals hj
    have hk := findIdx_nodup _ hn j x t hj
    simp only [hk]
    have ht : fs.tys[j]!.2 = t := by simp [getElem!_def, hj]
    rw [ht]

/-- **`S` names `main`'s struct type** in an environment of `main` where no local is
    named `S`. -/
theorem evalType_main {cx : Ctx} {pm : PkgCtx} {fi : Nat} {S : String} {fs : Fields}
    (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (hp : env.pkg = "main")
    (hl : env.lookup S = none) (ht : env.tenv = []) (g : St) :
    (evalType cx (n + 2) env (.ident S)).run.run g = (.ok (.named "main" S []), g) := by
  have h1 := h.pkg; have h2 := h.decl
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  have ho : nameOwner cx env S = some "main" := by
    unfold nameOwner; rw [hp]
    simp [h1, Std.HashMap.contains_eq_isSome_getElem?, h2]
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [hl, ht, ho, h1, h2]
  rfl

/-- **The constructor's literal `S{F1: e1, ..}`** in a function of `main`. -/
theorem evalExpr_ctor {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (hn : (fs.tys.map (·.1)).Nodup) (hf : FieldsOK cx fs)
    (n : Nat) (hd : 8 * fs.depth ≤ n) (env : Env)
    (hp : env.pkg = "main") (hl : env.lookup S = none) (ht : env.tenv = [])
    (es : List Expr) (he : es.length = fs.tys.length) (g : St) :
    (evalExpr cx (n + 9) env (.composite (some (.ident S)) (ctorElts fs es))).run.run g =
      (do let us ← evalConv cx (n + 7) env (fs.tys.zip es); pure (Val.struct_ (.named "main" S []) us)).run.run g := by
  rw [evalExpr.eq_def]
  simp only
  rw [grun_bind, evalType_main h (n + 6) env hp hl ht g]
  exact composite_main hs h hn hf n hd env es he g


/-- A value of `main.S`, converted to `main.S`: itself. -/
theorem convert_main (cx : Ctx) (n : Nat) (S : String) (ws : List Val) (g : St) :
    (convert cx (n + 1) (.named "main" S []) (.struct_ (.named "main" S []) ws)).run.run g =
      (.ok (.struct_ (.named "main" S []) ws), g) :=
  convert_same cx n _ g rfl


theorem kindOK_base (cx : Ctx) {k : Kind} (hb : k.base = true) : KindOK cx k := by
  cases k <;> simp_all [Kind.base, KindOK]

/-- A base kind's name, in an environment of `main`, which declares none of them: no
    package declares it there. -/
theorem nameOwner_base {cx : Ctx} {env : Env} {k : Kind} (hp : env.pkg = "main")
    (hpm : ∀ pm, cx.pkgs.get? "main" = some pm → ∀ x ∈ ["int", "bool", "string"], pm.objs.contains x = false)
    (hb : k.base = true) : nameOwner cx env (kindName k) = none := by
  have he : exported (kindName k) = false := by
    cases k <;> simp [Kind.base] at hb <;> rfl
  unfold nameOwner; rw [hp]
  split
  · rfl
  · rename_i pm hpm'
    have hn := hpm pm hpm' _ (kindName_mem hb)
    simp only [hn, he, Bool.false_eq_true, ite_false, Bool.not_false, ite_true]

/-- **A kind's type name** in a function of `main` (no local of that name, no generic
    parameter, and `main` declares no base kind's name): the kind's type. -/
theorem evalType_kindOK {cx : Ctx} (n : Nat) (env : Env) (k : Kind) (hk : KindOK cx k)
    (hp : env.pkg = "main") (hl : env.lookup (kindName k) = none) (ht : env.tenv = [])
    (hpm : ∀ pm, cx.pkgs.get? "main" = some pm → ∀ x ∈ ["int", "bool", "string"], pm.objs.contains x = false)
    (g : St) :
    (evalType cx (n + 2) env (.ident (kindName k))).run.run g = (.ok (kindTy k), g) := by
  cases k with
  | struct_ S fs =>
    obtain ⟨⟨pm, fi, h⟩, _⟩ := hk
    exact evalType_main h n env hp hl ht g
  | sealed_ T cs =>
    obtain ⟨⟨pm, fi, h⟩, _⟩ := hk
    exact evalType_declMain h.pkg h.decl n env hp hl ht g
  | _ =>
    refine evalType_kind cx n env _ g rfl hl ht ?_
    exact nameOwner_base hp hpm rfl

/-- Field `i` of `fs`: its name, whether it is a `var`, and its kind. -/
def Fields.get? : Fields → Nat → Option (String × Bool × Kind)
  | .nil, _ => none
  | .cons x m k _, 0 => some (x, m, k)
  | .cons _ _ _ r, i + 1 => r.get? i

/-- **Related struct values, field `i`**: galaspec's field value and GoCore's, related at
    the field's kind; a `val` field's GoCore value is `Immutable[T]{value: w'}` of a related,
    typed `w'`. -/
theorem fv_get : ∀ (fs : Fields) (vs : List Spec.Val) (ws : List Val) (i : Nat) (x : String) (m : Bool)
    (k : Kind), FV fs vs ws → fs.get? i = some (x, m, k) →
    ∃ v w, vs[i]? = some v ∧ ws[i]? = some w ∧
      (if m then KV k v w ∧ Typed w
       else ∃ w', w = .struct_ (immTy (kindTy k)) [w'] ∧ KV k v w' ∧ Typed w')
  | .nil, _, _, _, _, _, _, _, hg => by simp [Fields.get?] at hg
  | .cons _ _ _ _, [], _, _, _, _, _, hf, _ => by simp [FV] at hf
  | .cons _ _ _ _, _ :: _, [], _, _, _, _, hf, _ => by simp [FV] at hf
  | .cons y m' k' r, v :: vs, w :: ws, 0, x, m, k, hf, hg => by
    simp only [Fields.get?, Option.some.injEq, Prod.mk.injEq] at hg
    obtain ⟨rfl, rfl, rfl⟩ := hg
    exact ⟨v, w, rfl, rfl, hf.1⟩
  | .cons _ _ _ r, _ :: vs, _ :: ws, i + 1, x, m, k, hf, hg => by
    simpa using fv_get r vs ws i x m k hf.2 hg

/-- Field `i` of `fs` is the `i`-th of its names and types. -/
theorem tys_get : ∀ (fs : Fields) (i : Nat) (x : String) (m : Bool) (k : Kind),
    fs.get? i = some (x, m, k) → fs.tys[i]? = some (x, fieldTy m k)
  | .nil, _, _, _, _, hg => by simp [Fields.get?] at hg
  | .cons y m' k' r, 0, x, m, k, hg => by
    simp only [Fields.get?, Option.some.injEq, Prod.mk.injEq] at hg
    obtain ⟨rfl, rfl, rfl⟩ := hg; rfl
  | .cons _ _ _ r, i + 1, x, m, k, hg => by simpa [Fields.tys] using tys_get r i x m k hg

/-- Field `F` of `fs`, by name, the first of that name: its index, whether it is a `var`,
    and its kind. -/
def Fields.find (fs : Fields) (F : String) : Option (Nat × Bool × Kind) := do
  let i ← fs.tys.findIdx? (·.1 == F)
  let (_, m, k) ← fs.get? i
  pure (i, m, k)

/-- What finding field `F` gives: field `i` is `F`, the first of its name. -/
theorem find_some {fs : Fields} {F : String} {i : Nat} {m : Bool} {k : Kind}
    (h : fs.find F = some (i, m, k)) :
    fs.get? i = some (F, m, k) ∧ fs.tys.findIdx? (·.1 == F) = some i := by
  simp only [Fields.find, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
    Option.some.injEq] at h
  obtain ⟨j, hj, ⟨x, m', k'⟩, hg, he⟩ := h
  simp only [Prod.mk.injEq] at he
  obtain ⟨rfl, rfl, rfl⟩ := he
  have ht := tys_get fs _ x _ _ hg
  obtain ⟨hlt, hjF, -⟩ := List.findIdx?_eq_some_iff_getElem.mp hj
  have hx : x = F := by
    have := hjF
    rw [List.getElem?_eq_getElem hlt] at ht
    simp only [Option.some.injEq] at ht
    rw [ht] at this
    simpa using this
  subst hx
  exact ⟨hg, hj⟩

/-- **`x.F.Get()`, `F` a `val` field of `main.S`**, `x` a local holding the struct: the
    field's `Immutable[t]{value: w}` read in place, then `Get`: `w`, one step, two new cells
    (`evalCall_get`). -/
theorem evalCall_getField {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (x F : String) (cell i : Nat)
    (ws : List Val) (t : Ty) (w : Val) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (.struct_ (.named "main" S []) ws))
    (hi : fs.tys.findIdx? (·.1 == F) = some i) (hw : ws[i]? = some (.struct_ (immTy t) [w]))
    (hwt : w.ty = t) (hmt : w.materializeTyped = w) (hres : w.results = [w]) :
    (evalCall cx (n + 16) env (.selector (.selector (.ident x) F) "Get") [] false).run.run g =
      (.ok [w],
        { g with
          steps := k
          cells := (g.cells.push (Val.struct_ (immTy t) [w])).push (Val.struct_ (immTy t) [w])
          types := (g.types.push (immTy t)).push (immTy t) }) :=
  evalCall_get hs n env (.selector (.ident x) F) (fun _ h => by cases h) t w _ g g k hk
    (operand_selMain hs h (n + 3) env x F cell i ws _ g hl hc hi hw) hwt hmt hres

/-- **`e.F` as an operand, `e` any operand of `main.S`** (no package name): field `F` of
    its value, addressable where `e` is. -/
theorem operand_sel {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (e : Expr) (F : String) (i : Nat)
    (ws : List Val) (w : Val) (l : Option Loc) (g g' : St)
    (he : ∀ q, e = .ident q → (env.lookup q).isSome = true)
    (hop : (operand cx (n + 9) env e).run.run g = (.ok (.struct_ (.named "main" S []) ws, l), g'))
    (hi : fs.tys.findIdx? (·.1 == F) = some i) (hw : ws[i]? = some w) :
    (operand cx (n + 10) env (.selector e F)).run.run g =
      (.ok (w, l.map fun l => ⟨l.cell, l.path ++ [i]⟩), g') := by
  have hf := field_main hs h (n + 1) ws F i hi g'
  simp only [show n + 1 + 8 = n + 9 from rfl, hw, Option.map_some] at hf
  rw [show n + 10 = (n + 9) + 1 from rfl, operand.eq_def]
  simp only
  cases e
  case ident q =>
    have hq : (env.lookup q).isNone = false := by
      have := he q rfl; cases hh : env.lookup q <;> simp_all
    simp only [hq, Bool.false_eq_true, ite_false]
    rw [grun_bind, hop]; simp only; rw [grun_bind, hf]; rfl
  all_goals (rw [grun_bind, hop]; simp only; rw [grun_bind, hf]; rfl)

/-- **`e.F` as an expression, `e` any operand of `main.S`** (no package name): field `F`
    of its value. -/
theorem evalExpr_sel {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String}
    {fs : Fields} (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (e : Expr) (F : String) (i : Nat)
    (ws : List Val) (w : Val) (l : Option Loc) (g g' : St)
    (he : ∀ q, e = .ident q → (env.lookup q).isSome = true)
    (hop : (operand cx (n + 9) env e).run.run g = (.ok (.struct_ (.named "main" S []) ws, l), g'))
    (hi : fs.tys.findIdx? (·.1 == F) = some i) (hw : ws[i]? = some w) :
    (evalExpr cx (n + 11) env (.selector e F)).run.run g = (.ok w, g') := by
  have hf := field_main hs h n ws F i hi g'
  simp only [hw, Option.map_some] at hf
  have hsel : (selectOn cx (n + 9) (.struct_ (.named "main" S []) ws) l F).run.run g' = (.ok w, g') := by
    rw [selectOn.eq_def]; simp only; rw [grun_bind, hf]; rfl
  rw [evalExpr.eq_def]
  simp only
  unfold selector
  cases e
  case ident q =>
    have hq : (env.lookup q).isNone = false := by
      have := he q rfl; cases hh : env.lookup q <;> simp_all
    simp only [hq, Bool.false_eq_true, ite_false]
    rw [grun_bind, hop]; exact hsel
  all_goals (rw [grun_bind, hop]; exact hsel)

/-- `e.F` as an operand, `e` (no package name) stopping: the same stop. -/
theorem operand_sel_err (cx : Ctx) (n : Nat) (env : Env) (e : Expr) (F : String) (er : Stop) (g g' : St)
    (he : ∀ q, e = .ident q → (env.lookup q).isSome = true)
    (hop : (operand cx (n + 9) env e).run.run g = (.error er, g')) :
    (operand cx (n + 10) env (.selector e F)).run.run g = (.error er, g') := by
  rw [show n + 10 = (n + 9) + 1 from rfl, operand.eq_def]
  simp only
  cases e
  case ident q =>
    have hq : (env.lookup q).isNone = false := by
      have := he q rfl; cases hh : env.lookup q <;> simp_all
    simp only [hq, Bool.false_eq_true, ite_false]
    rw [grun_bind, hop]
  all_goals (rw [grun_bind, hop])

/-- `e.F` as an expression, `e` (no package name) stopping: the same stop. -/
theorem evalExpr_sel_err (cx : Ctx) (n : Nat) (env : Env) (e : Expr) (F : String) (er : Stop) (g g' : St)
    (he : ∀ q, e = .ident q → (env.lookup q).isSome = true)
    (hop : (operand cx (n + 9) env e).run.run g = (.error er, g')) :
    (evalExpr cx (n + 11) env (.selector e F)).run.run g = (.error er, g') := by
  rw [evalExpr.eq_def]
  simp only
  unfold selector
  cases e
  case ident q =>
    have hq : (env.lookup q).isNone = false := by
      have := he q rfl; cases hh : env.lookup q <;> simp_all
    simp only [hq, Bool.false_eq_true, ite_false]
    rw [grun_bind, hop]
  all_goals (rw [grun_bind, hop])

/-- `x.Get()`, `x` (no name) stopping as an operand: the same stop. -/
theorem evalCall_get_err (cx : Ctx) (n : Nat) (env : Env) (x : Expr) (hx : ∀ q, x ≠ .ident q) (er : Stop)
    (g g' : St) (hop : (operand cx (n + 13) env x).run.run g = (.error er, g')) :
    (evalCall cx (n + 16) env (.selector x "Get") [] false).run.run g = (.error er, g') := by
  have hty : (typeOf? cx (n + 15) env (.selector x "Get")).run.run g = (.ok none, g) := by
    unfold typeOf?
    cases x <;> first | (exact absurd rfl (hx _)) | rfl
  have hdf : (declaredFunc? cx (n + 15) env (.selector x "Get")).run.run g = (.ok none, g) := by
    unfold declaredFunc?
    cases x <;> first | (exact absurd rfl (hx _)) | rfl
  have hred : (evalCall cx (n + 16) env (.selector x "Get") [] false).run.run g =
      (do let fv ← evalExpr cx (n + 15) env (.selector x "Get")
          let vs ← evalArgs cx (n + 15) env []
          callValue cx (n + 15) fv vs false).run.run g := by
    rw [evalCall.eq_2]
    simp only [grun_bind, hty]
    cases x <;> (try exact absurd rfl (hx _)) <;> (simp only []; rw [grun_bind, hdf]; simp only [grun_bind])
  have hsel : ∀ g0, (selector cx (n + 14) env x "Get").run.run g0 =
      (do let (v, l) ← operand cx (n + 13) env x
          selectOn cx (n + 13) v l "Get").run.run g0 := fun g0 => by
    unfold selector
    cases x <;> (try exact absurd rfl (hx _)) <;> rfl
  rw [hred, grun_bind, evalExpr.eq_def]
  simp only
  rw [hsel, grun_bind, hop]

/-- An operand that is a call or a composite literal: its value, not addressable. -/
theorem operand_value (c : Ctx) (n : Nat) (env : Env) (e : Expr)
    (he : (∃ f as d, e = .call f as d) ∨ (∃ t es, e = .composite t es)) (g : St) :
    (operand c (n + 1) env e).run.run g =
      (do let v ← evalExpr c n env e; pure (v, (none : Option Loc))).run.run g := by
  rw [operand.eq_def]
  rcases he with ⟨f, as, d, rfl⟩ | ⟨t, es, rfl⟩ <;> rfl

/-- A local as an operand: its cell's value, there. -/
theorem operand_local (c : Ctx) (n : Nat) (env : Env) (x : String) (cell : Nat) (w : Val) (g : St)
    (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some w) (hp : ∀ what, w ≠ .poison what) :
    (operand c (n + 1) env (.ident x)).run.run g = (.ok (w, some ⟨cell, []⟩), g) := by
  rw [operand.eq_def]
  simp only [hl, grun_bind, loadCell, gget_run, hc]
  cases w <;> first | (exact absurd rfl (hp _)) | rfl

/-- The targets a field read is lowered on: a local, a call, a composite literal. -/
def selOK : Expr → Bool
  | .ident _ | .call .. | .composite .. => true
  | _ => false

/-- **A field read's target as an operand**: its value as an expression, at some location
    (a local's cell; none for a call or a composite literal), or the same stop. -/
theorem operand_selOK (c : Ctx) (n : Nat) (env : Env) (le : Expr) (hs : selOK le = true) (g : St)
    (hid : ∀ x, le = .ident x → ∃ cell w, env.lookup x = some cell ∧ g.cells[cell]? = some w ∧
      (∀ what, w ≠ .poison what) ∧ x ≠ "_") :
    ∃ l, (operand c (n + 2) env le).run.run g =
      (Except.map (fun v => (v, l)) ((evalExpr c (n + 1) env le).run.run g).1,
        ((evalExpr c (n + 1) env le).run.run g).2) := by
  have hval : ∀ (he : (∃ f as d, le = .call f as d) ∨ (∃ t es, le = .composite t es)),
      ∃ l, (operand c (n + 2) env le).run.run g =
        (Except.map (fun v => (v, l)) ((evalExpr c (n + 1) env le).run.run g).1,
          ((evalExpr c (n + 1) env le).run.run g).2) := fun he => by
    refine ⟨none, ?_⟩
    rw [operand_value c (n + 1) env le he g, grun_bind]
    rcases (evalExpr c (n + 1) env le).run.run g with ⟨r, g'⟩
    cases r <;> rfl
  cases le with
  | ident x =>
    obtain ⟨cell, w, hl, hc, hp, hx⟩ := hid x rfl
    refine ⟨some ⟨cell, []⟩, ?_⟩
    rw [operand_local c (n + 1) env x cell w g hl hc hp, evalExpr_local c n env x cell w g hl hc hp hx]
    rfl
  | call f as d => exact hval (Or.inl ⟨f, as, d, rfl⟩)
  | composite t es => exact hval (Or.inr ⟨t, es, rfl⟩)
  | _ => simp [selOK] at hs

/-- **`le.F`, `F` a `var` field of `main.S`**, `le` a local, call or composite literal: the
    field of `le`'s value, or `le`'s stop. -/
theorem selVar_go {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String} {fs : Fields}
    (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (le : Expr) (F : String) (i : Nat)
    (hsel : selOK le = true) (g : St)
    (hid : ∀ x, le = .ident x → ∃ cell w, env.lookup x = some cell ∧ g.cells[cell]? = some w ∧
      (∀ what, w ≠ .poison what) ∧ x ≠ "_")
    (hi : fs.tys.findIdx? (·.1 == F) = some i) :
    (∀ ws w g', (evalExpr cx (n + 8) env le).run.run g = (.ok (.struct_ (.named "main" S []) ws), g') →
      ws[i]? = some w → (evalExpr cx (n + 11) env (.selector le F)).run.run g = (.ok w, g')) ∧
    (∀ er g', (evalExpr cx (n + 8) env le).run.run g = (.error er, g') →
      (evalExpr cx (n + 11) env (.selector le F)).run.run g = (.error er, g')) := by
  obtain ⟨l, hop⟩ := operand_selOK cx (n + 7) env le hsel g hid
  have he : ∀ q, le = .ident q → (env.lookup q).isSome = true := fun q hq => by
    obtain ⟨cell, -, hl, -⟩ := hid q hq; simp [hl]
  refine ⟨fun ws w g' hr hw => ?_, fun er g' hr => ?_⟩
  · rw [hr] at hop
    exact evalExpr_sel hs h n env le F i ws w l g g' he hop hi hw
  · rw [hr] at hop
    exact evalExpr_sel_err cx n env le F er g g' he hop

/-- **`le.F.Get()`, `F` a `val` field of `main.S`**, `le` a local, call or composite literal:
    the value the field holds, one step and two new cells, or `le`'s stop. -/
theorem selVal_go {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {fi : Nat} {S : String} {fs : Fields}
    (h : StructOK cx pm fi S fs) (n : Nat) (env : Env) (le : Expr) (F : String) (i : Nat)
    (hsel : selOK le = true) (g : St)
    (hid : ∀ x, le = .ident x → ∃ cell w, env.lookup x = some cell ∧ g.cells[cell]? = some w ∧
      (∀ what, w ≠ .poison what) ∧ x ≠ "_")
    (hi : fs.tys.findIdx? (·.1 == F) = some i) :
    (∀ ws t w g' k, (evalExpr cx (n + 11) env le).run.run g = (.ok (.struct_ (.named "main" S []) ws), g') →
      ws[i]? = some (.struct_ (immTy t) [w]) → g'.steps = k + 1 → w.ty = t → w.materializeTyped = w →
      w.results = [w] →
      (evalExpr cx (n + 17) env (.call (.selector (.selector le F) "Get") [] false)).run.run g =
        (.ok w,
          { g' with
            steps := k
            cells := (g'.cells.push (Val.struct_ (immTy t) [w])).push (Val.struct_ (immTy t) [w])
            types := (g'.types.push (immTy t)).push (immTy t) })) ∧
    (∀ er g', (evalExpr cx (n + 11) env le).run.run g = (.error er, g') →
      (evalExpr cx (n + 17) env (.call (.selector (.selector le F) "Get") [] false)).run.run g =
        (.error er, g')) := by
  obtain ⟨l, hop⟩ := operand_selOK cx (n + 10) env le hsel g hid
  have he : ∀ q, le = .ident q → (env.lookup q).isSome = true := fun q hq => by
    obtain ⟨cell, -, hl, -⟩ := hid q hq; simp [hl]
  have hc : evalExpr cx (n + 17) env (.call (.selector (.selector le F) "Get") [] false) =
      (do Val.single (← evalCall cx (n + 16) env (.selector (.selector le F) "Get") [] false)) := by
    rw [evalExpr]
  rw [hc]
  refine ⟨fun ws t w g' k hr hw hk hwt hmt hres => ?_, fun er g' hr => ?_⟩
  · rw [hr] at hop
    have hos := operand_sel hs h (n + 3) env le F i ws _ l g g' he hop hi hw
    rw [grun_bind, evalCall_get hs n env (.selector le F) (fun _ h => by cases h) t w _ g g' k hk hos hwt hmt hres]
    rfl
  · rw [hr] at hop
    have hos := operand_sel_err cx (n + 3) env le F er g g' he hop
    rw [grun_bind, evalCall_get_err cx n env (.selector le F) (fun _ h => by cases h) er g g' hos]

/-! ### Kinds of values in a package's functions -/

/-- **A kind a function of package `P` may hold a value of**: a base kind, or (in `main`) a
    struct `main` declares as the lowering writes it. -/
def KindP (cx : Ctx) (P : String) (k : Kind) : Prop := k.base = true ∨ (P = "main" ∧ KindOK cx k)

theorem kindP_base (cx : Ctx) (P : String) {k : Kind} (hb : k.base = true) : KindP cx P k := Or.inl hb

/-- A struct `main` declares is named none of `int`, `bool`, `string`. -/
theorem structOK_name {cx : Ctx} {pm : PkgCtx} {fi : Nat} {S : String} {fs : Fields}
    (h : StructOK cx pm fi S fs) : S ∉ ["int", "bool", "string"] := by
  intro hm
  have hn := h.names S hm
  have hd := h.decl
  simp only [Std.HashMap.get?_eq_getElem?] at hd
  simp [Std.HashMap.contains_eq_isSome_getElem?, hd] at hn

/-- A sealed type `main` declares is named none of `int`, `bool`, `string`. -/
theorem sealedOK_name {cx : Ctx} {pm : PkgCtx} {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) : T ∉ ["int", "bool", "string"] := by
  intro hm
  have hn := h.names T hm
  have hd := h.decl
  simp only [Std.HashMap.get?_eq_getElem?] at hd
  simp [Std.HashMap.contains_eq_isSome_getElem?, hd] at hn

/-- **A kind's type name** in a function of `P` (no local of that name, no generic
    parameter, no declaration of `P` naming a base kind): the kind's type. -/
theorem evalType_kindP {cx : Ctx} {P : String} (n : Nat) (env : Env) (k : Kind) (hk : KindP cx P k)
    (hp : env.pkg = P) (hl : env.lookup (kindName k) = none) (ht : env.tenv = [])
    (ho : ∀ k : Kind, k.base = true → nameOwner cx env (kindName k) = none) (g : St) :
    (evalType cx (n + 2) env (.ident (kindName k))).run.run g = (.ok (kindTy k), g) := by
  rcases hk with hb | ⟨rfl, hk⟩
  · exact evalType_kind cx n env k g hb hl ht (ho k hb)
  · cases k with
    | struct_ S fs =>
      obtain ⟨⟨pm, fi, h⟩, _⟩ := hk
      exact evalType_main h n env hp hl ht g
    | sealed_ T cs =>
      obtain ⟨⟨pm, fi, h⟩, _⟩ := hk
      exact evalType_declMain h.pkg h.decl n env hp hl ht g
    | _ => exact evalType_kind cx n env _ g rfl hl ht (ho _ rfl)

/-- A value of a kind converted to the kind's type: its default (itself, unless an untyped
    constant). -/
theorem convert_kv (cx : Ctx) (n : Nat) {k : Kind} {v : Spec.Val} {w : Val} (hkv : KV k v w) (g : St) :
    (convert cx (n + 2) (kindTy k) w).run.run g = (.ok (defaultVal w), g) := by
  cases k with
  | struct_ S fs =>
    cases v <;> cases w <;> simp [KV] at hkv
    obtain ⟨_, rfl, _⟩ := hkv
    exact convert_main cx (n + 1) S _ g
  | sealed_ T cs =>
    cases v <;> cases w <;> simp [KV] at hkv
    obtain ⟨_, rfl, _⟩ := hkv
    exact convert_main cx (n + 1) T _ g
  | _ => exact convert_kind cx n v w _ g hkv.1 hkv.2

/-- A value of a base kind is `VRel`'s, of that kind. -/
theorem kv_vrel {k : Kind} {v : Spec.Val} {w : Val} (hb : k.base = true) (h : KV k v w) :
    VRel v w ∧ valKind v = some k := (kv_base hb).1 h

theorem unaryKind_base {op : String} {k k' : Kind} (h : unaryKind op k = some k') : k.base = true := by
  unfold unaryKind at h; split at h <;> simp_all [Kind.base]

theorem binaryKind_base {op : String} {kl kr k : Kind} (h : binaryKind op kl kr = some k) :
    kl.base = true ∧ kr.base = true := by
  cases kl <;> cases kr <;> simp only [Kind.base, and_self, true_and, and_true] <;>
    (unfold binaryKind at h; split at h <;> simp_all [Kind.base])

/-- A value of a struct kind is a struct value on both sides. -/
theorem kv_struct {S : String} {fs : Fields} {v : Spec.Val} {w : Val} (h : KV (.struct_ S fs) v w) :
    ∃ vs ws, v = .struct_ S vs ∧ w = .struct_ (.named "main" S []) ws ∧ FV fs vs ws := by
  cases v <;> cases w <;> simp [KV] at h
  obtain ⟨rfl, rfl, h⟩ := h
  exact ⟨_, _, rfl, rfl, h⟩

/-- A value of a sealed kind is a sealed value and a struct value of `main.T`. -/
theorem kv_sealed {T : String} {cs : Cases} {v : Spec.Val} {w : Val} (h : KV (.sealed_ T cs) v w) :
    ∃ c vs ws tag fl, v = .sealed T c vs ∧ w = .struct_ (.named "main" T []) ws ∧
      cs.lookup c = some (tag, fl) ∧ BVals fl vs ∧ ws = sealedWs cs fl vs tag := by
  cases v <;> cases w <;> simp [KV] at h
  obtain ⟨rfl, rfl, tag, fl, h1, h2, h3⟩ := h
  exact ⟨_, _, _, tag, fl, rfl, rfl, h1, h2, h3⟩

/-- `vrel_default` for values of a kind. -/
theorem kv_default {k : Kind} {v : Spec.Val} {w : Val} (h : KV k v w) :
    KV k v (defaultVal w) ∧ ¬ UInt (defaultVal w) ∧ (∀ t b, defaultVal w ≠ .bool (.untyped t) b) ∧
      (∀ t s, defaultVal w ≠ .str (.untyped t) s) := by
  cases k with
  | struct_ S fs =>
    obtain ⟨vs, ws, rfl, rfl, _⟩ := kv_struct h
    exact ⟨h, by simp [defaultVal, UInt], by simp [defaultVal], by simp [defaultVal]⟩
  | sealed_ T cs =>
    obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed h
    exact ⟨h, by simp [defaultVal, UInt], by simp [defaultVal], by simp [defaultVal]⟩
  | _ =>
    obtain ⟨hvd, hr⟩ := vrel_default h.1
    exact ⟨⟨hvd, h.2⟩, hr⟩

theorem kv_not_ref {k : Kind} {v : Spec.Val} {w : Val} (h : KV k v w) : ∀ n, v ≠ .ref n := by
  cases k with
  | struct_ S fs => obtain ⟨vs, ws, rfl, rfl, _⟩ := kv_struct h; simp
  | sealed_ T cs => obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed h; simp
  | _ => exact vrel_not_ref h.1

theorem kv_not_unit {k : Kind} {v : Spec.Val} {w : Val} (h : KV k v w) : v ≠ .unit := by
  rintro rfl
  cases k with
  | struct_ S fs => obtain ⟨vs, ws, h1, _⟩ := kv_struct h; cases h1
  | sealed_ T cs => obtain ⟨c, vs, ws, -, -, h1, _⟩ := kv_sealed h; cases h1
  | _ => cases h.1

theorem kv_results {k : Kind} {v : Spec.Val} {w : Val} (h : KV k v w) : w.results = [w] := by
  cases k with
  | struct_ S fs => obtain ⟨vs, ws, rfl, rfl, _⟩ := kv_struct h; rfl
  | sealed_ T cs => obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed h; rfl
  | _ => exact results_of_vrel h.1
end Gala.M5
