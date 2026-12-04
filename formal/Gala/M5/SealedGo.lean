/-
  # M5, step 4b: GoCore's runs of a sealed case's constructor

  The transformer declares, for a sealed type `T` with a case `C(F1 K1, ..)` of tag `t`:

  ```
  type T struct { F1 std.Immutable[K1]; ..; _variant uint8 }
  const ( _T_C uint8 = t; .. )
  type C struct {}
  func (_ C) Apply(F1 K1, ..) T { return T{F1: std.NewImmutable(F1), .., _variant: _T_C} }
  ```

  and writes the constructor `C(a1, ..)` as `C{}.Apply(a1, ..)`. This file runs that call in
  GoCore: the receiver `C{}` (a struct of no fields, its method value saved in a cell),
  `Apply`'s body (one step, a cell per parameter, and one `std.NewImmutable` per field),
  giving the Go struct `sealedWs` of the case's values.
-/
import Gala.M5.StructGo

namespace Gala.M5
open Gala.GoCore.Full

/-- The name of a case's tag constant, `_T_C`. -/
def tagName (T C : String) : String := "_" ++ T ++ "_" ++ C

/-- The elements of `Apply`'s literal: `F: std.NewImmutable(F)` for each field, then
    `_variant: _T_C`. -/
def applyElts (T C : String) (fl : List (String × BKind)) : List Expr :=
  fl.map (fun xb => .keyValue (.ident xb.1) (.call newImmSel [.ident xb.1] false)) ++
    [.keyValue (.ident "_variant") (.ident (tagName T C))]

/-- `Apply`'s body: `return T{..}`. -/
def applyBody (T C : String) (fl : List (String × BKind)) : List Stmt :=
  [.ret [.composite (some (.ident T)) (applyElts T C fl)]]

/-- A case's fields as the parameters of `Apply`. -/
def flKinds (fl : List (String × BKind)) : List (String × Kind) := fl.map fun xb => (xb.1, xb.2.kind)

/-- `Apply`, as GoCore's method table holds it (declared in file `fi`, receiver `_ C`). -/
def applyMethod (fi : Nat) (T C : String) (cs : Cases) (fl : List (String × BKind)) : Method :=
  { file := fi, recvName := "_", ptr := false, recvTParams := [], sig := .mk ((flKinds fl).map fun xk => .mk [xk.1] (.ident (kindName xk.2))) [.mk [] (.ident (kindName (.sealed_ T cs)))] false,
    body := some (applyBody T C fl) }

/-- `uint8` represents the tags below `256`. -/
theorem uint8_represents (t : Nat) (ht : t < 256) : IntKind.uint8.represents (t : Int) = true := by
  have h1 : ((t : Int) % 256) = t := Int.emod_eq_of_lt (by omega) (by omega)
  simp [IntKind.represents, IntKind.wrap, IntKind.signed, IntKind.bits]
  exact h1

/-- **A tag constant `_T_C`** (`const _T_C uint8 = t`, `t < 256`) read in a function of
    `main` with no local of its name: the typed constant `uint8(t)`, no step. -/
theorem evalExpr_tag {cx : Ctx} {pm : PkgCtx} {fi : Nat} {T : String} {cs : Cases}
    (h : SealedOK cx pm fi T cs) (n : Nat) (env : Env) (x : String) (tag fiK i : Nat)
    (hc : pm.objs.get? x = some (.const fiK (some (.ident "uint8")) (some (.intLit tag)) i))
    (ht : tag < 256) (hp : env.pkg = "main") (hl : env.lookup x = none) (hx : x ≠ "_") (g : St) :
    (evalExpr cx (n + 6) env (.ident x)).run.run g = (.ok (.int (.int .uint8) tag), g) := by
  have hpm := h.pkg
  simp only [Std.HashMap.get?_eq_getElem?] at hpm hc
  have ho : nameOwner cx env x = some "main" := by
    unfold nameOwner; rw [hp]
    simp [hpm, Std.HashMap.contains_eq_isSome_getElem?, hc]
  have hu := evalType_uint8 h (n + 2) fiK g
  simp only [mainEnv] at hu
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

/-- A value of a `BKind`: `baseGo` of it is `VRel`'s, typed, its own default. -/
theorem bval_go {b : BKind} {v : Spec.Val} (h : BVal b v) :
    VRel v (baseGo v) ∧ valKind v = some b.kind ∧ defaultVal (baseGo v) = baseGo v ∧
      (baseGo v).ty = kindTy b.kind := by
  obtain ⟨hk, hr⟩ := h
  cases b <;> cases v <;> simp [valKind, BKind.kind] at hk
  · exact ⟨.int _ (hr _ rfl), rfl, rfl, rfl⟩
  · exact ⟨.bool _, rfl, rfl, rfl⟩
  · exact ⟨.str _, rfl, rfl, rfl⟩

/-- **`std.NewImmutable(x)`, `x` a local holding `baseGo v`** (`v` of a `BKind`): one step,
    a new cell, and `Immutable[K]{value: baseGo v}`. -/
theorem newImm_local {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (q : Nat) (env : Env) (x : String)
    (cell : Nat) (b : BKind) (v : Spec.Val) (hv : BVal b v) (g : St) (j : Nat) (hj : g.steps = j + 1)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (baseGo v)) (hx : x ≠ "_") :
    (evalExpr cx (q + 13) env (.call newImmSel [.ident x] false)).run.run g =
      (.ok (.struct_ (immTy (kindTy b.kind)) [baseGo v]),
        { g with steps := j, cells := g.cells.push (baseGo v), types := g.types.push (kindTy b.kind) }) := by
  obtain ⟨hvr, hk, hd, -⟩ := bval_go hv
  have hgr : genericRef? cx env (.ident x) = none := by simp [genericRef?, hl]
  have hpo : ∀ what, baseGo v ≠ .poison what := by
    intro what h; cases v <;> simp [baseGo] at h <;> simp [valKind] at hk
  rw [show q + 13 = (q + 12) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [grun_bind, show q + 12 = (q + 10) + 2 from rfl, evalCall_newImm hs (q + 10) env (.ident x) g hq himp hgr,
    grun_bind]
  have hargs : (evalArgs cx (q + 10 + 1) env [.ident x]).run.run g = (.ok [baseGo v], g) := by
    simp only [evalArgs, grun_bind, show q + 10 = (q + 9) + 1 from rfl, evalExpr_local cx (q + 9) env x cell (baseGo v) g hl hc hpo hx]
    rw [results_of_vrel hvr]; rfl
  rw [hargs]
  simp only
  rw [callValue_newImm_kind hs q _ hvr hk g j hj, hd]
  rfl

/-! ### `Apply`'s literal -/

/-- A sealed value's Go struct while `Apply`'s literal is built: the slots of the fields of
    `P` set, every other slot zero, `_variant` still `0`. -/
def sealedVals (cs : Cases) (P : List (String × BKind)) (vs : List Spec.Val) : List Val :=
  (slotsOf cs).map (fun xb => slotGo P vs xb.1 xb.2) ++ [.int (.int .uint8) 0]

theorem slotGo_snoc (P : List (String × BKind)) (x : String) (bx : BKind) (vs : List Spec.Val)
    (hx : x ∉ P.map (·.1)) (y : String) (b : BKind) :
    slotGo (P ++ [(x, bx)]) vs y b =
      if y = x then .struct_ (immTy (kindTy b.kind)) [baseGo (vs.getD P.length .unit)] else slotGo P vs y b := by
  unfold slotGo
  rw [List.findIdx?_append]
  by_cases hy : y = x
  · subst hy
    have hn : P.findIdx? (fun a => a.1 == y) = none := by
      rw [List.findIdx?_eq_none_iff]
      intro a ha
      simp only [beq_eq_false_iff_ne]
      rintro h; subst h; exact hx (List.mem_map_of_mem ha)
    simp [hn]
  · have hn : [(x, bx)].findIdx? (fun a => a.1 == y) = none := by
      simp [List.findIdx?_cons, Ne.symm hy]
    simp only [hy, ite_false, hn, Option.map_none, Option.or_none]

/-- Setting the slot at `x`'s index: the slot of name `x` replaced. -/
theorem map_set_slot {β : Type} : ∀ {L : List (String × BKind)}, (L.map (·.1)).Nodup → ∀ {j : Nat} {x : String}
    {b : BKind}, L[j]? = some (x, b) → ∀ (f : String × BKind → β) (u : β) (z : List β),
    (L.map f ++ z).set j u = L.map (fun yb => if yb.1 = x then u else f yb) ++ z
  | [], _, _, _, _, hj, _, _, _ => by simp at hj
  | a :: L, hn, 0, x, b, hj, f, u, z => by
    simp only [List.getElem?_cons_zero, Option.some.injEq] at hj; subst hj
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hn
    have : ∀ yb ∈ L, yb.1 ≠ x := fun yb hyb he => hn.1 ⟨yb, hyb, he⟩
    simp only [List.map_cons, List.cons_append, List.set_cons_zero, ite_true, List.cons.injEq, true_and]
    congr 1
    exact List.map_congr_left fun yb hyb => by simp [this yb hyb]
  | a :: L, hn, j + 1, x, b, hj, f, u, z => by
    simp only [List.getElem?_cons_succ] at hj
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hn
    have hax : a.1 ≠ x := by
      rintro rfl; exact hn.1 ⟨(a.1, b), List.mem_of_getElem? hj, rfl⟩
    simp only [List.map_cons, List.cons_append, List.set_cons_succ, hax, ite_false,
      map_set_slot hn.2 hj f u z]

theorem lookup_mem {β : Type} {l : List (String × β)} {a : String} {b : β} (h : l.lookup a = some b) :
    (a, b) ∈ l := by
  induction l with
  | nil => cases h
  | cons kv l ih =>
    obtain ⟨k, v⟩ := kv
    simp only [List.lookup] at h
    by_cases hk : a = k
    · subst hk; simp at h; subst h; exact List.mem_cons_self ..
    · have : (a == k) = false := by simp [hk]
      rw [this] at h
      exact List.mem_cons_of_mem _ (ih h)

/-- The element of `Apply`'s literal for field `x`: `x: std.NewImmutable(x)`. -/
def kvNewImm (xb : String × BKind) : Expr := .keyValue (.ident xb.1) (.call newImmSel [.ident xb.1] false)

theorem applyElts_eq (T C : String) (fl : List (String × BKind)) :
    applyElts T C fl = fl.map kvNewImm ++ [.keyValue (.ident "_variant") (.ident (tagName T C))] := rfl

/-- GoCore's state after the `NewImmutable`s of `Apply`'s literal for the fields `L`, from
    field index `k` on: a cell each, holding the field's value. -/
def applySt (vs : List Spec.Val) : Nat → List (String × BKind) → St → St
  | _, [], g => g
  | k, (_, b) :: L, g => applySt vs (k + 1) L
      { g with cells := g.cells.push (baseGo (vs.getD k .unit)), types := g.types.push (kindTy b.kind) }

theorem applySt_steps (vs : List Spec.Val) : ∀ (k : Nat) (L : List (String × BKind)) (g : St) (a : Nat),
    applySt vs k L { g with steps := a } = { applySt vs k L g with steps := a }
  | _, [], _, _ => rfl
  | k, (_, b) :: L, g, a => by
    simp only [applySt]
    rw [← applySt_steps vs (k + 1) L _ a]

theorem slotTys_get : ∀ (l : List (String × BKind)) (k : Nat),
    (slotFields l).tys[k]? = l[k]?.map fun xb => (xb.1, immTy (kindTy xb.2.kind))
  | [], _ => rfl
  | (x, b) :: l, 0 => rfl
  | (x, b) :: l, k + 1 => by simp [slotFields, Fields.tys, slotTys_get l k]

theorem lookup_snd : ∀ {l : List (String × BKind)}, (l.map (·.1)).Nodup → ∀ {yb : String × BKind} {b : BKind},
    yb ∈ l → l.lookup yb.1 = some b → yb.2 = b
  | [], _, _, _, h, _ => by cases h
  | a :: l, hn, yb, b, hm, hl => by
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hn
    rcases List.mem_cons.mp hm with rfl | hm
    · simp [List.lookup] at hl; exact hl
    · have hne : (yb.1 == a.1) = false := by
        simp only [beq_eq_false_iff_ne]; intro he; exact hn.1 ⟨yb, hm, he⟩
      simp only [List.lookup, hne] at hl
      exact lookup_snd hn.2 hm hl

theorem sealedTys_nodup_slots {cs : Cases} (h : ((sealedTys cs).map (·.1)).Nodup) :
    ((slotsOf cs).map (·.1)).Nodup := by
  have hn : (slotFields (slotsOf cs)).tys.map (·.1) = (slotsOf cs).map (·.1) := by
    generalize slotsOf cs = l
    induction l with
    | nil => rfl
    | cons a l ih => obtain ⟨x, b⟩ := a; simp [slotFields, Fields.tys, ih]
  simp only [sealedTys, List.map_append] at h
  rw [hn] at h
  exact (List.nodup_append.mp h).1

/-- **The `NewImmutable`s of `Apply`'s literal**, for the fields `L` after those of `P`
    (`fl = P ++ L`), each parameter a local holding its value: each slot set in turn, one
    step and one cell each. -/
theorem forIn_apply {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (q : Nat) (env : Env) (cs : Cases)
    (fl : List (String × BKind)) (vs : List Spec.Val)
    (body : Expr → List Val × Nat → GM (ForInStep (List Val × Nat)))
    (hb : ∀ x e vals j k, (sealedTys cs).findIdx? (·.1 == x) = some k → body (.keyValue (.ident x) e) (vals, j) =
      (do let v ← evalExpr cx (q + 13) env e; let u ← convert cx (q + 13) (sealedTys cs)[k]!.2 v
          pure (.yield (vals.set k u, j + 1))))
    (hnd : ((sealedTys cs).map (·.1)).Nodup) (hfn : (fl.map (·.1)).Nodup)
    (hag : ∀ y b, (y, b) ∈ fl → (slotsOf cs).lookup y = some b)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hpar : ∀ i y b, fl[i]? = some (y, b) → y ≠ "_" ∧ BVal b (vs.getD i .unit)) :
    ∀ (L P : List (String × BKind)) (g : St) (j s0 : Nat), fl = P ++ L → g.steps = s0 + L.length →
      (∀ i y b, fl[i]? = some (y, b) → ∃ c, env.lookup y = some c ∧ g.cells[c]? = some (baseGo (vs.getD i .unit))) →
      (forIn (L.map kvNewImm) (sealedVals cs P vs, j) body).run.run g =
        (.ok (sealedVals cs fl vs, j + L.length), { applySt vs P.length L g with steps := s0 })
  | [], P, g, j, s0, hf, hst, _ => by
    simp only [List.append_nil] at hf; subst hf
    have : { g with steps := s0 } = g := by cases g; simp_all
    simp [applySt, this]
    rfl
  | (x, b) :: L, P, g, j, s0, hf, hst, hc => by
    have hiP : fl[P.length]? = some (x, b) := by simp [hf]
    obtain ⟨hx_, hbv⟩ := hpar _ _ _ hiP
    obtain ⟨c, hlc, hcc⟩ := hc _ _ _ hiP
    have hlk := hag x b (by rw [hf]; simp)
    obtain ⟨k, hk⟩ := List.mem_iff_getElem?.mp (lookup_mem hlk)
    have hsn := sealedTys_nodup_slots hnd
    have htk : (sealedTys cs)[k]? = some (x, immTy (kindTy b.kind)) := by
      have hkl : k < (slotsOf cs).length := (List.getElem?_eq_some_iff.mp hk).1
      have hkl' : k < (slotFields (slotsOf cs)).tys.length := by
        have := slotTys_get (slotsOf cs) k; rw [hk] at this
        exact (List.getElem?_eq_some_iff.mp this).1
      unfold sealedTys
      rw [List.getElem?_append_left hkl', slotTys_get, hk]
      rfl
    have hfi := findIdx_nodup _ hnd k x _ htk
    have hk! : (sealedTys cs)[k]!.2 = immTy (kindTy b.kind) := by simp [getElem!_def, htk]
    simp only [List.map_cons, List.forIn_cons]
    rw [kvNewImm, hb x _ _ j k hfi, hk!]
    dsimp only
    rw [grun_bind, grun_bind, newImm_local hs q env x c b _ hbv g (s0 + L.length) (by rw [hst]; simp; omega) hq himp hlc hcc hx_]
    simp only [grun_bind]
    have hcv := convert_same cx (q + 12) (.struct_ (immTy (kindTy b.kind)) [baseGo (vs.getD P.length .unit)])
      { g with steps := s0 + L.length, cells := g.cells.push (baseGo (vs.getD P.length .unit)),
               types := g.types.push (kindTy b.kind) } rfl
    simp only [Val.ty] at hcv
    rw [show q + 13 = (q + 12) + 1 from rfl, hcv]
    simp only [run_pureM, grun_bind]
    have hset : (sealedVals cs P vs).set k (.struct_ (immTy (kindTy b.kind)) [baseGo (vs.getD P.length .unit)]) =
        sealedVals cs (P ++ [(x, b)]) vs := by
      unfold sealedVals
      rw [map_set_slot hsn hk]
      congr 1
      refine List.map_congr_left fun yb hyb => ?_
      have hxP : x ∉ P.map (·.1) := by
        rw [hf] at hfn
        simp only [List.map_append, List.map_cons] at hfn
        exact fun hm => (List.nodup_append.mp hfn).2.2 _ hm _ (List.mem_cons_self ..) rfl
      rw [slotGo_snoc P x b vs hxP]
      by_cases hy : yb.1 = x
      · have hb' : yb.2 = b := lookup_snd hsn hyb (by rw [hy]; exact hlk)
        simp [hy, hb']
      · simp [hy]
    rw [hset]
    let u0 : Val := baseGo (vs.getD P.length .unit)
    let g2 : St := { g with cells := g.cells.push u0, types := g.types.push (kindTy b.kind) }
    let g1 : St := { g2 with steps := s0 + L.length }
    have ih := forIn_apply hs q env cs fl vs body hb hnd hfn hag hq himp hpar L (P ++ [(x, b)]) g1 (j + 1) s0
      (by rw [hf]; simp) rfl (fun i y b' hi => by
        obtain ⟨c', h1, h2⟩ := hc i y b' hi
        refine ⟨c', h1, ?_⟩
        have hlt : c' < g.cells.size := (Array.getElem?_eq_some_iff.mp h2).1
        show (g.cells.push u0)[c']? = _
        rw [Array.getElem?_push, if_neg (Nat.ne_of_lt hlt)]; exact h2)
    rw [ih, applySt_steps]
    simp only [List.length_append, List.length_singleton, List.length_cons, applySt]
    rw [show j + 1 + L.length = j + (L.length + 1) by omega]
    rfl

end Gala.M5
