/-
  # M7: `main` from the initialized state (the std route, step 2)

  A transpiled program that imports the GALA `std` holds the whole standard library, with
  `go_builtins` and Go's `errors`, not the excerpt the reference lowering writes
  (`stdExcerpt`, `stdExcerptS`). M5's simulation of `main` (`main_correct`, `main_fuel`) is
  proved for every context meeting `FunRel` and every state meeting `Inv3`, so it applies
  to the transpiler's own program `q` directly, once three things are known of the context
  `buildCtx (Order.gc q)` its run reads:

  * its package `main` is the lowering's (`MainEq`), read with the same import names;
  * its `std` holds what `StdOptOK` asks (`stdOptOKb`, decided on the real package): the
    excerpt's declarations, each verbatim in the file the package's own table gives, and no
    `uint8` or `bool` of its own;
  * no package is `fmt`.

  Then `FunRel` carries over from the lowering's context (`funRel_tr`). Everything else the
  real program holds (more declarations and methods of `std`, `go_builtins`, `errors`,
  their package-level variables, poisoned or not) is just another context meeting these
  hypotheses: the simulation reads none of it. `main` starts from the state initialization
  ends in (`runProgramAt_init`, `initCheck_sound`), which meets `Inv3` because nothing was
  printed (`footOK`) and cells and types stay in step (`initLoop_sync`).

  `validateStd_correct` and `validateStd_diverge` are M5's whole-program statements for
  `q` itself, with the budget `m ≥ max(D, (K + progS) * n + 3 + S)`: the depth `D` and
  steps `S` `initCheck` accepted, on top of M6's bound.
-/
import Gala.M6.InitCheck
import Gala.M6.SynEq
import Gala.M5.Program

namespace Gala.M6

open Gala Gala.GoCore.Full Gala.M5

/-! ## Contexts that agree on `main`

Every fact `FunRel` states of package `main` reads the context only through
`cx.pkgs.get? "main"`; so it holds of any context whose `main` is the same. -/

section Transfer
variable {c c' : Ctx} (hm : c'.pkgs.get? "main" = c.pkgs.get? "main")
include hm

theorem importOf_tr {env : Env} (he : env.pkg = "main") (x : String) : importOf c' env x = importOf c env x := by
  unfold importOf; rw [he, hm]

theorem methodOf_tr (T m : String) : methodOf c' "main" T m = methodOf c "main" T m := by
  unfold methodOf; rw [hm]

theorem _root_.Gala.M5.MainOK.tr {pm : PkgCtx} {fi : Nat} (h : MainOK c pm fi) : MainOK c' pm fi :=
  ⟨hm ▸ h.pkg, (importOf_tr hm rfl _).trans h.imp, h.names⟩

theorem _root_.Gala.M5.StructOK.tr {pm : PkgCtx} {fi : Nat} {S : String} {fs : Fields} (h : StructOK c pm fi S fs) :
    StructOK c' pm fi S fs :=
  { h.toMainOK.tr hm with decl := h.decl, local_ := h.local_, fields := h.fields }

theorem _root_.Gala.M5.SealedOK.tr {pm : PkgCtx} {fi : Nat} {T : String} {cs : Cases} (h : SealedOK c pm fi T cs) :
    SealedOK c' pm fi T cs :=
  { h.toMainOK.tr hm with decl := h.decl, local_ := h.local_, u8 := h.u8 }

set_option linter.unusedSectionVars false in
mutual
theorem kindOK_tr : ∀ k, KindOK c k → KindOK c' k
  | .struct_ _ fs, ⟨⟨pm, fi, h⟩, hn, hf⟩ => ⟨⟨pm, fi, h.tr hm⟩, hn, fieldsOK_tr fs hf⟩
  | .sealed_ _ _, ⟨⟨pm, fi, h⟩, hn⟩ => ⟨⟨pm, fi, h.tr hm⟩, hn⟩
  | .int, _ | .bool, _ | .str, _ => trivial
theorem fieldsOK_tr : ∀ fs, FieldsOK c fs → FieldsOK c' fs
  | .nil, _ => trivial
  | .cons _ _ k r, ⟨h1, h2⟩ => ⟨kindOK_tr k h1, fieldsOK_tr r h2⟩
end

theorem _root_.Gala.M5.CaseOK.tr {pm : PkgCtx} {T C : String} {cs : Cases} {tag : Nat} {fl : List (String × BKind)}
    (h : CaseOK c pm T C cs tag fl) : CaseOK c' pm T C cs tag fl := by
  obtain ⟨fiC, hC⟩ := h.ty
  obtain ⟨fiA, hA, hmA⟩ := h.method
  exact { h with ty := ⟨fiC, hC.tr hm⟩, method := ⟨fiA, hA.tr hm, (methodOf_tr hm _ _).trans hmA⟩ }

theorem _root_.Gala.M5.UnapplyOK.tr {pm : PkgCtx} {T C : String} {cs : Cases} {tag : Nat} {fl : List (String × BKind)}
    (h : UnapplyOK c pm T C cs tag fl) : UnapplyOK c' pm T C cs tag fl := by
  obtain ⟨fiC, hC⟩ := h.ty
  obtain ⟨fiU, hU, hmU⟩ := h.method
  exact { h with ty := ⟨fiC, hC.tr hm⟩, method := ⟨fiU, hU.tr hm, (methodOf_tr hm _ _).trans hmU⟩ }

/-- **`FunRel` carries over** to a context with the same `main`, a standard library
    holding the excerpt (`StdOptOK`) and no package `fmt`. -/
theorem funRel_tr {K : Nat} {sg : Sigs} {ds : Spec.Decls} (h : FunRel K sg ds c "main")
    {ps : PkgCtx} (hs : StdOptOK c' ps) (hf : c'.pkgs.get? "fmt" = none) : FunRel K sg ds c' "main" where
  notStd := h.notStd
  noTmp := h.noTmp
  pkg := hm ▸ h.pkg
  structs S fs hS := by
    obtain ⟨h1, h2, h3, h4, -⟩ := h.structs S fs hS
    exact ⟨h1, kindOK_tr hm _ h2, h3, h4, ps, hs.toStdOK⟩
  sealeds T cs hT := by
    obtain ⟨h1, h2, h3, -⟩ := h.sealeds T cs hT
    exact ⟨h1, kindOK_tr hm _ h2, h3, ps, hs.toStdOK⟩
  cases C T cs hC := by
    obtain ⟨h1, pm, tag, fl, v, h2, h3, h4⟩ := h.cases C T cs hC
    exact ⟨h1, pm, tag, fl, v, hm ▸ h2, h3.tr hm, h4⟩
  std S fs hS p f fi tps sig b hp hf' :=
    (importOf_tr hm rfl _).trans (h.std S fs hS p f fi tps sig b (hm ▸ hp) hf')
  fmt hfm := ⟨hf, fun p f fi tps sig b hp hf' =>
    (importOf_tr hm rfl _).trans ((h.fmt hfm).2 p f fi tps sig b (hm ▸ hp) hf')⟩
  ar := h.ar
  unapply T cs C tag fl hT hl := by
    obtain ⟨_, pm, fi, -, h1, h2, h3⟩ := h.unapply T cs C tag fl hT hl
    exact ⟨ps, pm, fi, hs, h1.tr hm, h2, h3.tr hm⟩

end Transfer

/-! ## The standard library, decided

`stdOptOKb` decides `StdOptOK` on a context: each declaration of the excerpt, compared
with `SynEq`'s sound equalities, in the file the package's table gives. -/

/-- Equality of package-level objects, decided (`objEq_sound`). Variables never compare
    equal: the excerpt declares none. -/
def objEq : Obj → Obj → Bool
  | .func a tps s b, .func a' tps' s' b' => a == a' && eqFs tps tps' && eqSig s s' && eqOSs b b'
  | .type a s, .type a' s' => a == a' && eqTS s s'
  | .const a t v i, .const a' t' v' i' => a == a' && eqOE t t' && eqOE v v' && i == i'
  | _, _ => false

theorem objEq_sound : ∀ {a b : Obj}, objEq a b = true → a = b
  | .func .., .func .., h => by
    simp only [objEq, Bool.and_eq_true, beq_iff_eq] at h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [h1, eqFs_sound _ _ h2, eqSig_sound _ _ h3, eqOSs_sound _ _ h4]
  | .type .., .type .., h => by
    simp only [objEq, Bool.and_eq_true, beq_iff_eq] at h
    rw [h.1, eqTS_sound _ _ h.2]
  | .const .., .const .., h => by
    simp only [objEq, Bool.and_eq_true, beq_iff_eq] at h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [h1, eqOE_sound _ _ h2, eqOE_sound _ _ h3, h4]
  | .func .., .type .., h | .func .., .var .., h | .func .., .const .., h
  | .type .., .func .., h | .type .., .var .., h | .type .., .const .., h
  | .var .., _, h | .const .., .func .., h | .const .., .type .., h | .const .., .var .., h => by
    simp [objEq] at h

/-- Equality of methods, decided (`methEq_sound`). -/
def methEq (a b : Method) : Bool :=
  a.file == b.file && a.recvName == b.recvName && a.ptr == b.ptr && a.recvTParams == b.recvTParams &&
    eqSig a.sig b.sig && eqOSs a.body b.body

theorem methEq_sound {a b : Method} (h : methEq a b = true) : a = b := by
  simp only [methEq, Bool.and_eq_true, beq_iff_eq] at h
  obtain ⟨⟨⟨⟨⟨h1, h2⟩, h3⟩, h4⟩, h5⟩, h6⟩ := h
  have h5 := eqSig_sound _ _ h5
  have h6 := eqOSs_sound _ _ h6
  cases a; cases b
  simp_all

/-- `p` declares `x` as `o`. -/
def objIs (p : PkgCtx) (x : String) (o : Obj) : Bool :=
  match p.objs.get? x with
  | some o' => objEq o' o
  | none => false

theorem objIs_sound {p : PkgCtx} {x : String} {o : Obj} (h : objIs p x o = true) : p.objs.get? x = some o := by
  unfold objIs at h; split at h
  · rename_i o' ho; rw [ho, objEq_sound h]
  · cases h

/-- `p`'s method table holds `me` at `k`. -/
def methIs (p : PkgCtx) (k : String) (me : Method) : Bool :=
  match p.methods.get? k with
  | some me' => methEq me' me
  | none => false

theorem methIs_sound {p : PkgCtx} {k : String} {me : Method} (h : methIs p k me = true) :
    p.methods.get? k = some me := by
  unfold methIs at h; split at h
  · rename_i me' hme; rw [hme, methEq_sound h]
  · cases h

/-- `StdOptOK` of the package `p`, decided. -/
def stdPkgOK (p : PkgCtx) : Bool :=
  objIs p "Immutable" (.type (immFile p) immSpec) &&
  objIs p "NewImmutable" (.func (immFile p) immTps newImmSig (some newImmBody)) &&
  methIs p "Immutable.Get" (getMethod (immFile p)) &&
  objIs p "Option" (.type (optFile p) optSpec) &&
  objIs p "Some" (.type (optFile p) (optCaseSpec "Some")) &&
  objIs p "None" (.type (optFile p) (optCaseSpec "None")) &&
  objIs p "Tuple" (.type (tupFile p) tupleSpec) &&
  objIs p "_Option_Some" (.const (optFile p) (some (.ident "uint8")) (some (.intLit 1)) 0) &&
  objIs p "_Option_None" (.const (optFile p) (some (.ident "uint8")) (some (.intLit 0)) 1) &&
  methIs p "Some.Apply" (someApplyMethod (optFile p)) &&
  methIs p "None.Apply" (noneApplyMethod (optFile p)) &&
  !p.objs.contains "uint8" &&
  methIs p "Option.isSome" (isSomeMethod (optFile p)) &&
  methIs p "Option.IsDefined" (isDefinedMethod (optFile p)) &&
  !p.objs.contains "bool"

/-- **The standard library of `c` holds the excerpt**, decided. -/
def stdOptOKb (c : Ctx) : Bool :=
  match c.pkgs.get? stdPath with
  | some p => stdPkgOK p
  | none => false

theorem stdOptOKb_sound {c : Ctx} (h : stdOptOKb c = true) : ∃ p, StdOptOK c p := by
  unfold stdOptOKb at h
  split at h
  · rename_i p hp
    simp only [stdPkgOK, Bool.and_eq_true, Bool.not_eq_true'] at h
    obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨h1, h2⟩, h3⟩, h4⟩, h5⟩, h6⟩, h7⟩, h8⟩, h9⟩, h10⟩, h11⟩, h12⟩, h13⟩, h14⟩, h15⟩ := h
    exact ⟨p, ⟨⟨hp, objIs_sound h1, objIs_sound h2, methIs_sound h3⟩, objIs_sound h4, objIs_sound h5,
      objIs_sound h6, objIs_sound h7, objIs_sound h8, objIs_sound h9, methIs_sound h10, methIs_sound h11, h12,
      methIs_sound h13, methIs_sound h14, h15⟩⟩
  · cases h

/-! ## The transpiler's program, read

`buildCtx` keeps the last package of a path; with the paths distinct, a package's entry is
the package read with the program's package names (`namesOf`). Those names only name a
file's imports, so `main` read in two programs is the same where its imports get the same
names (`buildPkg_names`). -/

theorem forIn_congr_mem {m : Type → Type} [Monad m] {α β : Type} :
    ∀ (l : List α) (b : β) {f g : α → β → m (ForInStep β)}, (∀ a ∈ l, ∀ b, f a b = g a b) →
      forIn l b f = forIn l b g
  | [], _, _, _, _ => rfl
  | a :: l, b, f, g, h => by
    simp only [List.forIn_cons]
    rw [h a (List.mem_cons_self ..)]
    congr 1; funext r; cases r with
    | done => rfl
    | yield c => exact forIn_congr_mem l c fun x hx => h x (List.mem_cons_of_mem _ hx)

/-- A package read with two maps of package names that name its imports alike is the same. -/
theorem buildPkg_names (n n' : Std.HashMap String String) (p : Package)
    (h : ∀ f ∈ p.files, ∀ i ∈ f.imports, importName n i = importName n' i) : buildPkg n p = buildPkg n' p := by
  unfold buildPkg
  simp only [Id.run]
  rw [forIn_congr_mem p.files _ (g := ?g)]
  intro f hf b
  have : f.imports.map (fun i => (importName n i, i.path)) = f.imports.map (fun i => (importName n' i, i.path)) :=
    List.map_congr_left fun i hi => by rw [h f hf i hi]
  simp only [this]

/-- The package names `buildCtx` reads a program's imports with. -/
def namesOf (prog : Program) : Std.HashMap String String :=
  prog.packages.foldl (fun m p => m.insert p.path p.name) {}

theorem buildCtx_get {prog : Program} (hn : (prog.packages.map (·.path)).Nodup) {pk : Package}
    (hpk : pk ∈ prog.packages) : (buildCtx prog).pkgs.get? pk.path = some (buildPkg (namesOf prog) pk) := by
  rw [Std.HashMap.get?_eq_getElem?]
  exact foldl_insert_mem (buildPkg (namesOf prog)) Package.path _ _ hn pk hpk

theorem buildCtx_none {prog : Program} {x : String} (h : prog.packages.any (·.path == x) = false) :
    (buildCtx prog).pkgs.get? x = none := by
  rw [Std.HashMap.get?_eq_getElem?]
  show (prog.packages.foldl (fun (m : Std.HashMap String PkgCtx) d => m.insert d.path (buildPkg (namesOf prog) d)) ∅)[x]? = none
  rw [foldl_insert_not_mem (buildPkg (namesOf prog)) Package.path _ _ x fun d hd he => by
    simp only [List.any_eq_false, beq_iff_eq] at h; exact h d hd he]
  simp

/-- The package `main` of a program. -/
def mainPkgOf (prog : Program) : Option Package := prog.packages.find? (·.path == "main")

/-- **`main` of `gq` is the lowering's `main`**, decided: the same package, each program's
    paths distinct, and `main`'s imports named alike in both. -/
def mainEqb (lq gq : Program) : Bool :=
  match mainPkgOf lq, mainPkgOf gq with
  | some ml, some mg =>
    eqPkg mg ml && decide (lq.packages.map (·.path)).Nodup && decide (gq.packages.map (·.path)).Nodup &&
      ml.files.all fun f => f.imports.all fun i => importName (namesOf gq) i == importName (namesOf lq) i
  | _, _ => false

theorem mainEqb_sound {lq gq : Program} (h : mainEqb lq gq = true) :
    (buildCtx gq).pkgs.get? "main" = (buildCtx lq).pkgs.get? "main" := by
  unfold mainEqb at h
  split at h
  · rename_i ml mg hl hg
    simp only [Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true, beq_iff_eq] at h
    obtain ⟨⟨⟨he, hnl⟩, hng⟩, hi⟩ := h
    have he := eqPkg_sound he
    subst he
    have pl := List.find?_some hl
    have pg := List.find?_some hg
    simp only [beq_iff_eq] at pl pg
    rw [← pl, buildCtx_get hnl (List.mem_of_find?_eq_some hl), buildCtx_get hng (List.mem_of_find?_eq_some hg),
      buildPkg_names _ _ _ hi]
  · cases h

/-! ## `main` after initialization -/

/-- What a run does after initialization: call `main`. -/
def mainCall (c : Ctx) (d : Nat) : GM (Option String) := do
  let mainFn ← funcVal c d c.main "main" []
  let _ ← callValue c d mainFn [] false
  pure none

/-- How a run ends on a stop: a panic's text, else the stop. -/
def endH (c : Ctx) (d : Nat) : Stop → GM (Option String)
  | .panic v runtime => do
    let text ← if runtime then asStr v else panicText c d v
    pure (some text)
  | e => throw e

theorem runGo_split (c : Ctx) (d : Nat) : runGo c d = tryCatch (initLoop c d >>= fun _ => mainCall c d) (endH c d) := rfl

/-- **The state `main` runs from is the state `initCheck` examined** (pinned below): a run
    of `q` with depth and steps `m` is `initRun q m m`, then, where that ends `ok`, `main`
    from the state it ends in. -/
theorem runProgramAt_init (q : Program) (m : Nat) :
    runProgramAt .gc q m m = finish (match initRun q m m with
      | (.ok (), σ) => (tryCatch (mainCall (buildCtx (Order.gc q)) m) (endH (buildCtx (Order.gc q)) m)).run.run σ
      | (.error e, σ) => (endH (buildCtx (Order.gc q)) m e).run.run σ) := by
  rw [runProgramAt_eq, runGo_split, gtryCatch, grun_bind]
  unfold initRun initRunIn
  rcases (initLoop (buildCtx (Order.gc q)) m).run.run (initSt m) with ⟨r, σ⟩
  rcases r with e | ⟨⟩
  · rfl
  · simp only [gtryCatch]

section MainRun
variable {c : Ctx} {p : PkgCtx} {lb : List Stmt} (hmain : c.main = "main") (hpk : c.pkgs.get? "main" = some p)
  (hobj : p.objs.get? "main" = some (.func 0 [] mainSig (some lb)))
include hmain hpk hobj

/-- `main` called from any state: its body, one step, a list of deferred calls of its own. -/
theorem mainCall_run (N : Nat) (g : St) :
    (tryCatch (mainCall c (N + 3)) (endH c (N + 3))).run.run g = (tryCatch (do
        let _ ← callBody c (N + 2) { pkg := "main", file := 0, tenv := [] } mainSig (some lb) none [] false
        pure none) (endH c (N + 3))).run.run g := by
  simp only [mainCall, gtryCatch, grun_bind]
  rw [hmain, funcVal_main c p lb hpk hobj N g]
  simp only
  rw [callValue_main c p lb hpk hobj _ (N + 2) g]

end MainRun

end Gala.M6
