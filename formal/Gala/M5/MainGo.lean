/-
  # M5 step 5a1: `main` and `Println`

  `lowerMain`: the reference lowering of a program's `main`, no parameter and no result,
  its body a block of step 3's statements (`val`/`var`, `if`, blocks; expressions by
  `lowerC`, calls of the lowered functions included) and `Println(a1, .., an)` statements,
  each `ai` of kind `int`, `bool` or `string`, as Go's `fmt.Println(l1, .., ln)` (the file
  imports `fmt`), inside `if` branches and blocks too.

  `main_correct`: from related states (`Inv3`, no local yet), galaspec's run of `main`'s
  body and GoCore's run of the lowered one end alike: normally, or with the same panic,
  with equal outputs, GoCore spending no more steps. Printing is the step that changes the
  output on both sides, so `main`'s statements are related by `ResM`, step 3's `ResL3` with
  the output allowed to grow (`GFrameO`, `SFrameO`) and kept equal by `Inv3`. The text a
  `Println` of base values prints is the same on both sides by `println_correct`, which
  relates the two models of `fmt`; GoCore's model is trusted and tested against `go run`.
-/
import Gala.M5.Loop
import Gala.M5.PrintGo

namespace Gala.M5

open Gala.GoCore.Full

/-! ## The runs of a `Println` statement -/

section PrintRun
open Gala.Spec (eval)

/-- `Println` names galaspec's builtin: no function, struct or case of the program is named
    so (with no local or package-level variable of that name, `resolve` reaches the builtin);
    and no function, struct, sealed type or case is named `fmt`, so the file can import `fmt`
    under its own name (the CLI aliases the import otherwise, and Go rejects `import "fmt"`
    beside a package-level `fmt`). -/
def PrintlnDs (ds : Spec.Decls) : Prop :=
  ds.funcs.lookup "Println" = none ∧ ds.structs.lookup "Println" = none ∧ ds.variant? "Println" = none ∧
    ds.funcs.lookup "fmt" = none ∧ ds.structs.lookup "fmt" = none ∧ ds.sealeds.lookup "fmt" = none ∧
    ds.variant? "fmt" = none

instance (ds : Spec.Decls) : Decidable (PrintlnDs ds) := by unfold PrintlnDs; infer_instance

theorem resolve_println {ds : Spec.Decls} (hd : PrintlnDs ds) {locals globals : Spec.Env}
    (hl : Spec.lookup locals "Println" = none) (hg : Spec.lookup globals "Println" = none) :
    Spec.resolve ds locals globals "Println" = .print true := by
  obtain ⟨h1, h2, h3, -⟩ := hd
  simp [Spec.resolve, Spec.lookupVar, hl, hg, h1, h2, h3]

/-- galaspec's `Println(args)`: one step, the arguments left to right, then the text
    printed. -/
theorem eval_println_run (ds : Spec.Decls) (d k : Nat) (args : List Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1)
    (hres : Spec.resolve ds s.locals s.globals "Println" = .print true) (hn : ∀ a ∈ args, Spec.isNamed a = false) :
    (eval ds (d + 1) (.call (.name "Println") args)).run.run s =
      match (Spec.evalList ds d args).run.run { s with steps := k } with
      | (.ok vs, t) => (do Spec.printable ds vs; Spec.emit (Spec.Print.println ds vs) ds; pure Spec.Val.unit :
          Spec.M Spec.Val).run.run t
      | (.error e, t) => (.error e, t) := by
  rw [eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  simp only [Spec.run_liftM, Spec.run_getCore]
  rw [show s.globals = ({ s with steps := k } : Spec.St).globals from rfl,
    show s.locals = ({ s with steps := k } : Spec.St).locals from rfl] at hres
  simp only [hres]
  have : args.any Spec.isNamed = false := by simpa using hn
  simp only [this, Bool.false_eq_true, ite_false, Spec.run_bind_eq]
  rcases (Spec.evalList ds d args).run.run { s with steps := k } with ⟨r, t⟩
  cases r <;> rfl

theorem brel_mem : ∀ {vs : List Spec.Val} {ws : List Val}, BRel vs ws → ∀ v ∈ vs, ∃ w, VRel v w
  | [], [], _, _, h => by simp at h
  | v :: vs, w :: ws, ⟨hv, hvs⟩, x, hx => by
    simp only [List.mem_cons] at hx
    rcases hx with rfl | hx
    · exact ⟨w, hv⟩
    · exact brel_mem hvs x hx
  | [], _ :: _, h, _, _ => h.elim
  | _ :: _, [], h, _, _ => h.elim

/-- Base values have no methods: `printable` lets them through. -/
theorem printable_base (ds : Spec.Decls) {vs : List Spec.Val} {ws : List Val} (h : BRel vs ws) (c : Spec.Core) :
    (Spec.printable ds vs).run.run c = (.ok (), c) := by
  unfold Spec.printable
  split
  · rename_i hc
    simp only [Bool.and_eq_true, List.any_eq_true] at hc
    obtain ⟨-, v, hv, hn⟩ := hc
    obtain ⟨w, hw⟩ := brel_mem h v hv
    cases hw <;> simp at hn
  · rfl

/-- galaspec's `Println` of base values: the text printed, the value `unit`. -/
theorem print_tail_run (ds : Spec.Decls) {vs : List Spec.Val} {ws : List Val} (h : BRel vs ws) {txt : String}
    (ht : Spec.Print.println ds vs = .ok txt) (t : Spec.St) :
    (do Spec.printable ds vs; Spec.emit (Spec.Print.println ds vs) ds; pure Spec.Val.unit : Spec.M Spec.Val).run.run t =
      (.ok .unit, { t with out := t.out ++ txt }) := by
  simp only [Spec.run_bind_eq, Spec.run_liftM, printable_base ds h, ht, Spec.emit, Spec.printed]
  rfl

end PrintRun

/-- `main`'s signature: no parameter, no result. -/
def mainSig : Sig := .mk [] [] false

/-- `main`'s `fmt.Println(args)`. -/
def printS (las : List Expr) : Stmt := .expr (.call (.selector (.ident "fmt") "Println") las false)

section GoPrint

theorem typeOf_fmt (cx : Ctx) (n : Nat) (env : Env) (f : String) (g : St)
    (hl : env.lookup "fmt" = none) (hi : importOf cx env "fmt" = some "fmt") (hp : cx.pkgs.get? "fmt" = none)
    (hf : f ≠ "Stringer") :
    (typeOf? cx (n + 1) env (.selector (.ident "fmt") f)).run.run g = (.ok none, g) := by
  rw [typeOf?]
  have hp' : cx.pkgs["fmt"]? = none := by simpa [Std.HashMap.get?_eq_getElem?] using hp
  simp [hl, hi, hp', libType?, hf]
  rfl

/-- GoCore's `fmt.Println(args)` statement, `fmt` the file's import of the package `fmt`
    (which the program does not hold) and no local: the arguments, then `fmtCall`. -/
theorem exec_print_run (cx : Ctx) (n : Nat) (env : Env) (las : List Expr) (g : St)
    (hl : env.lookup "fmt" = none) (hi : importOf cx env "fmt" = some "fmt") (hp : cx.pkgs.get? "fmt" = none) :
    (execStmt cx (n + 5) env (printS las)).run.run g =
      match (evalArgs cx (n + 2) env las).run.run g with
      | (.ok ws, g1) => match (fmtCall cx (n + 2) "Println" ws).run.run g1 with
        | (.ok _, g2) => (.ok env, g2)
        | (.error e, g2) => (.error e, g2)
      | (.error e, g1) => (.error e, g1) := by
  unfold printS
  rw [execStmt]
  simp only [grun_bind]
  rw [show n + 4 = (n + 3) + 1 from rfl, evalExpr_call]
  rw [show n + 3 = (n + 2) + 1 from rfl, evalCall]
  simp only [grun_bind, typeOf_fmt cx (n + 1) env "Println" g hl hi hp (by decide)]
  simp [hl, hi, fmtFuncs, spreadArgs, grun_bind]
  rcases (evalArgs cx (n + 2) env las).run.run g with ⟨r, g1⟩
  cases r with
  | error => rfl
  | ok ws =>
    simp only
    rcases (fmtCall cx (n + 2) "Println" ws).run.run g1 with ⟨r2, g2⟩
    cases r2 with
    | error => rfl
    | ok vs => cases vs with
      | nil => rfl
      | cons v vs => cases vs <;> rfl

end GoPrint

/-- The name GoCore gives `import "fmt"` (`importName`: the path's last element). The kernel
    does not evaluate `String.splitOn`, so it is unfolded here. -/
theorem fmt_split : "fmt".splitOn "/" = ["fmt"] := by
  have g0 : String.Pos.Raw.get "fmt" 0 = 'f' := by decide
  have g1 : String.Pos.Raw.get "fmt" ⟨1⟩ = 'm' := by decide
  have g2 : String.Pos.Raw.get "fmt" ⟨2⟩ = 't' := by decide
  have s0 : String.Pos.Raw.get "/" 0 = '/' := by decide
  have n0 : String.Pos.Raw.next "fmt" 0 = ⟨1⟩ := by decide
  have n1 : String.Pos.Raw.next "fmt" ⟨1⟩ = ⟨2⟩ := by decide
  have n2 : String.Pos.Raw.next "fmt" ⟨2⟩ = ⟨3⟩ := by decide
  have e1 : String.Pos.Raw.atEnd "fmt" ⟨1⟩ = false := by decide
  have e2 : String.Pos.Raw.atEnd "fmt" ⟨2⟩ = false := by decide
  have e3 : String.Pos.Raw.atEnd "fmt" ⟨3⟩ = true := by decide
  have x3 : String.Pos.Raw.extract "fmt" 0 ⟨3⟩ = "fmt" := by decide
  unfold String.splitOn
  simp
  rw [String.splitOnAux]
  simp [String.Pos.Raw.atEnd, g0, s0, n0]
  rw [String.splitOnAux]
  simp only [e1, g1, s0, Bool.false_eq_true, ite_false]
  simp [String.Pos.Raw.unoffsetBy, n1]
  rw [String.splitOnAux]
  simp only [e2, g2, s0, Bool.false_eq_true, ite_false]
  simp [String.Pos.Raw.unoffsetBy, n2]
  rw [String.splitOnAux]
  simp [e3, x3]

/-! ## The lowering of `main` -/

/-- The kinds of `Println`'s arguments: each one lowers (`lowerC`) to `int`, `bool` or
    `string`. -/
def printKinds (K : Nat) (sg : Sigs) (κ : String → Option Kind) : List Spec.Expr → Option (List Kind)
  | [] => some []
  | a :: as => match lowerC K sg κ a with
    | some (k, _) => if k.base then (printKinds K sg κ as).map (k :: ·) else none
    | none => none

mutual
/-- **The lowering of a statement of `main`**: step 3's declaration (`lowerS3`, no `return`),
    a block, an `if` with block branches, and `Println(a1, .., an)` (no local named `Println`
    or `fmt`; each argument positional and of a base kind) as Go's `fmt.Println(l1, .., ln)`. -/
def lowerM (K : Nat) (sg : Sigs) (κ : String → Option Kind) : Spec.Expr →
    Option ((String → Option Kind) × Stmt)
  | .call (.name f) args =>
    if f = "Println" ∧ κ "Println" = none ∧ κ "fmt" = none then do
      let ks ← printKinds K sg κ args
      let las ← lowerArgs K sg κ ks args
      pure (κ, printS las)
    else none
  | .decl m [x] false none [e] => lowerS3 K sg none κ (.decl m [x] false none [e])
  | .block ss => (lowerMs K sg κ ss).map fun (_, l) => (κ, .block l)
  | .ifStmt c (.block a) els =>
    match lowerC K sg κ c, lowerMs K sg κ a, lowerElseM K sg κ els with
    | some (.bool, lc), some (_, la), some le => some (κ, .if_ none lc la le)
    | _, _, _ => none
  | _ => none
def lowerElseM (K : Nat) (sg : Sigs) (κ : String → Option Kind) : Option Spec.Expr → Option (Option Stmt)
  | none => some none
  | some (.block ss) => (lowerMs K sg κ ss).map fun (_, l) => some (.block l)
  | some (.ifStmt c a els) => (lowerM K sg κ (.ifStmt c a els)).map fun (_, l) => some l
  | some _ => none
def lowerMs (K : Nat) (sg : Sigs) (κ : String → Option Kind) : List Spec.Expr →
    Option ((String → Option Kind) × List Stmt)
  | [] => some (κ, [])
  | s :: ss => do
    let (κ₁, l) ← lowerM K sg κ s
    let (κ₂, ls) ← lowerMs K sg κ₁ ss
    pure (κ₂, l :: ls)
end

mutual
/-- Whether a statement of `main` prints: a `Println` call, in it or in a nested block or
    branch. The lowered file imports `fmt` exactly when `main` prints (as the CLI writes it:
    Go rejects an unused import). -/
def printsM : Spec.Expr → Bool
  | .call (.name f) _ => f == "Println"
  | .block ss => printsMs ss
  | .ifStmt _ (.block a) els => printsMs a || printsElseM els
  | _ => false
def printsElseM : Option Spec.Expr → Bool
  | some (.block ss) => printsMs ss
  | some (.ifStmt c a els) => printsM (.ifStmt c a els)
  | _ => false
def printsMs : List Spec.Expr → Bool
  | [] => false
  | s :: ss => printsM s || printsMs ss
end

theorem printsM_ifBlock (c : Spec.Expr) (as : List Spec.Expr) (els : Option Spec.Expr) :
    printsM (.ifStmt c (.block as) els) = (printsMs as || printsElseM els) := by simp [printsM]

theorem printsElseM_if (c a : Spec.Expr) (els : Option Spec.Expr) :
    printsElseM (some (.ifStmt c a els)) = printsM (.ifStmt c a els) := by simp [printsElseM]

/-- Whether `main` prints. -/
def mainPrints (F : Spec.Func) : Bool :=
  match F.body with
  | .block ss => printsMs ss
  | _ => false

/-- **The lowering of `main`**: no parameter, no result, a block body of `main`'s statements
    (`lowerMs`, no local yet) in which no Go scope declares a name twice; `Println` names
    galaspec's builtin (`PrintlnDs`). -/
def lowerMain (K : Nat) (ds : Spec.Decls) (sg : Sigs) (F : Spec.Func) : Option (List Stmt) :=
  if F.params.isEmpty ∧ F.result.isNone ∧ PrintlnDs ds then
    match F.body with
    | .block ss => match lowerMs K sg (fun _ => none) ss with
      | some (_, lb) => if scopeOK [] lb = true then some lb else none
      | none => none
    | _ => none
  else none

theorem printKinds_base {K : Nat} {sg : Sigs} {κ : String → Option Kind} :
    ∀ {args : List Spec.Expr} {ks : List Kind}, printKinds K sg κ args = some ks → ∀ k ∈ ks, k.base = true
  | [], ks, h => by simp only [printKinds, Option.some.injEq] at h; subst h; simp
  | a :: as, ks, h => by
    simp only [printKinds] at h
    split at h
    · rename_i k l _
      split at h
      · rename_i hk
        simp only [Option.map_eq_some_iff] at h
        obtain ⟨ks', h', rfl⟩ := h
        intro k' hk'
        simp only [List.mem_cons] at hk'
        rcases hk' with rfl | hk'
        · exact hk
        · exact printKinds_base h' k' hk'
      · cases h
    · cases h

theorem krel_brel : ∀ {ks : List Kind} {vs : List Spec.Val} {ws : List Val}, (∀ k ∈ ks, k.base = true) →
    KRel ks vs ws → BRel vs ws
  | [], [], [], _, _ => trivial
  | k :: ks, v :: vs, w :: ws, hb, ⟨hv, hvs⟩ =>
    ⟨(kv_vrel (hb k (by simp)) hv).1, krel_brel (fun k' hk' => hb k' (by simp [hk'])) hvs⟩
  | [], [], _ :: _, _, h | [], _ :: _, _, _, h | _ :: _, [], _, _, h | _ :: _, _ :: _, [], _, h => h.elim

/-! ## Frames with output -/

/-- **GoCore's state after `main`'s code ran**: `GFrame`, the output allowed to change. -/
def GFrameO (g g' : St) : Prop :=
  Pre g.cells g'.cells ∧ Pre g.closures g'.closures ∧ Pre g.types g'.types ∧
    g.cells.size + g'.types.size = g'.cells.size + g.types.size ∧ g'.steps ≤ g.steps ∧
    { g' with cells := g.cells, types := g.types, steps := g.steps, closures := g.closures, out := g.out } = g

/-- **galaspec's state after `main`'s code ran**: `SFrame`, the output allowed to change. -/
def SFrameO (c c' : Spec.Core) : Prop := Pre c.heap c'.heap ∧ { c' with heap := c.heap, out := c.out } = c

theorem gframeO_of {g g' : St} (h : GFrame g g') : GFrameO g g' := by
  refine ⟨h.1, h.2.1, h.2.2.1, h.2.2.2.1, h.2.2.2.2.1, ?_⟩
  have e := h.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e ⊢; simp_all

theorem gframeO_trans {g₁ g₂ g₃ : St} (h₁ : GFrameO g₁ g₂) (h₂ : GFrameO g₂ g₃) : GFrameO g₁ g₃ := by
  refine ⟨pre_trans h₁.1 h₂.1, pre_trans h₁.2.1 h₂.2.1, pre_trans h₁.2.2.1 h₂.2.2.1,
    by have := h₁.2.2.2.1; have := h₂.2.2.2.1; omega, Nat.le_trans h₂.2.2.2.2.1 h₁.2.2.2.2.1, ?_⟩
  have e₁ := h₁.2.2.2.2.2; have e₂ := h₂.2.2.2.2.2
  cases g₁; cases g₂; cases g₃
  simp only [St.mk.injEq] at e₁ e₂ ⊢
  simp_all

theorem gframeO_out {g g' : St} (h : GFrameO g g') (o : String) : GFrameO g { g' with out := o } := by
  refine ⟨h.1, h.2.1, h.2.2.1, h.2.2.2.1, h.2.2.2.2.1, ?_⟩
  have e := h.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e ⊢; simp_all

theorem gframeO_defers {g g' : St} (h : GFrameO g g') : g'.defers = g.defers := by
  have e := h.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e; simp_all

theorem sframeO_of {c c' : Spec.Core} (h : SFrame c c') : SFrameO c c' := by
  refine ⟨h.1, ?_⟩
  have e := h.2; cases c; cases c'; simp only [Spec.Core.mk.injEq] at e ⊢; simp_all

theorem sframeO_trans {c₁ c₂ c₃ : Spec.Core} (h₁ : SFrameO c₁ c₂) (h₂ : SFrameO c₂ c₃) : SFrameO c₁ c₃ := by
  refine ⟨pre_trans h₁.1 h₂.1, ?_⟩
  have e₁ := h₁.2; have e₂ := h₂.2
  cases c₁; cases c₂; cases c₃
  simp only [Spec.Core.mk.injEq] at e₁ e₂ ⊢
  simp_all

theorem sframeO_parts {c c' : Spec.Core} (h : SFrameO c c') : c'.locals = c.locals ∧ c'.globals = c.globals := by
  have e := h.2; cases c; cases c'; simp only [Spec.Core.mk.injEq] at e; exact ⟨e.1, e.2.1⟩

theorem sframeO_mk {c c' : Spec.Core} (hh : Pre c.heap c'.heap) (hl : c'.locals = c.locals)
    (hg : c'.globals = c.globals) : SFrameO c c' := by
  refine ⟨hh, ?_⟩
  cases c; cases c'; simp_all

/-- Code that only added cells and printed the same text on both sides keeps the state
    relation. -/
theorem inv3_frameO {cx : Ctx} {P : String} {sg : Sigs} {κ : String → Option Kind} {c c' : Spec.Core}
    {g g' : St} {env : Env} (hi : Inv3 cx P sg κ c g env) (hs : SFrameO c c') (hg : GFrameO g g')
    (ho : c'.out = g'.out) : Inv3 cx P sg κ c' g' env := by
  obtain ⟨hl, hgl⟩ := sframeO_parts hs
  refine ⟨⟨locRel_mono hi.inv.loc hs.1 hl hg.1, ho, hi.inv.pre⟩, hi.pkg, hi.tenv, ?_, ?_, ?_, hi.std⟩
  · intro x hx; rw [hl]; exact hi.closed x hx
  · intro f hf; rw [hgl]; exact hi.globals f hf
  · have := hg.2.2.2.1; have := hi.sync; omega

/-! ## The results of `main`'s statements -/

/-- galaspec's panic and GoCore's agree, with equal outputs; GoCore's state framed. -/
def PanOKO (g : St) (pc : Spec.PanicClass) (m : String) (s' : Spec.St) : Except Stop α × St → Prop
  | r => ∃ pv g', r = (.error (.panic pv true), g') ∧ PanicRel pc m pv ∧ s'.out = g'.out ∧ GFrameO g g'

section Res
variable (cx : Ctx) (P : String) (sg : Sigs)

/-- **`main`'s statements' results agree**: ending normally, related states with the kinds
    `κ'` the list declared (`Inv3`, so equal outputs) and the file's `fmt` import in scope;
    a panic, the same panic with equal outputs. The `fmt` import is in scope where `main`
    prints (`pr`). No `return`: `main` has none, and an
    expression never ends with one. -/
def ResM (pr : Bool) (κ' : String → Option Kind) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop Env × St → Prop
  | (.ok _, s'), r => ∃ env' g', r = (.ok env', g') ∧ Inv3 cx P sg κ' s'.toCore g' env' ∧
      (pr = true → importOf cx env' "fmt" = some "fmt") ∧ Pre s.heap s'.heap ∧ s'.globals = s.globals ∧
      (∃ pre, s'.locals = pre ++ s.locals) ∧ GFrameO g g' ∧ Spent sg.S s s' g g'
  | (.error (.panic pc m), s'), r => PanOKO g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

end Res

/-- The same for a block or an `if` of `main`, which leaves galaspec's locals as they were. -/
def ResMU (sf : Nat) (Q : α → Prop) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop α × St → Prop
  | (.ok _, s'), r => ∃ a g', r = (.ok a, g') ∧ Q a ∧ SFrameO s.toCore s'.toCore ∧ s'.out = g'.out ∧
      GFrameO g g' ∧ Spent sf s s' g g'
  | (.error (.panic pc m), s'), r => PanOKO g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

section ResLemmas
variable {cx : Ctx} {P : String} {sg : Sigs}

theorem panOKO_trans {g g₁ : St} (hg : GFrameO g g₁) {pc m s'} {r : Except Stop α × St}
    (h : PanOKO g₁ pc m s' r) : PanOKO g pc m s' r := by
  obtain ⟨pv, g', hr, hp, ho, hg'⟩ := h
  exact ⟨pv, g', hr, hp, ho, gframeO_trans hg hg'⟩

theorem panOKO_of {s s' : Spec.St} {g : St} (hso : s.out = g.out) {pc m} {r : Except Stop α × St}
    (h : PanOK s g pc m s' r) : PanOKO g pc m s' r := by
  obtain ⟨pv, g', hr, hp, ho, hg⟩ := h
  exact ⟨pv, g', hr, hp, by rw [ho, hso, gframe_out hg], gframeO_of hg⟩

/-- A list, from its first statement. -/
theorem resM_after {pr : Bool} {κ' : String → Option Kind} {s t : Spec.St} {g g₁ : St}
    (hh : Pre s.heap t.heap) (hgl : t.globals = s.globals) (hg : GFrameO g g₁)
    (hsp : Spent sg.S s t g g₁) {pre : List (String × Spec.Binding)} (hl : t.locals = pre ++ s.locals)
    {sr : Except Spec.Stop Spec.Val × Spec.St} {r : Except Stop Env × St}
    (h : ResM cx P sg pr κ' t g₁ sr r) : ResM cx P sg pr κ' s g sr r := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOKO_trans hg h
    | ret => exact h.elim
    | _ => trivial
  · obtain ⟨env', g', hr, hinv, hf, hh', hgl', ⟨pre', hl'⟩, hg', hsp'⟩ := h
    exact ⟨env', g', hr, hinv, hf, pre_trans hh hh', hgl'.trans hgl, ⟨pre' ++ pre, by rw [hl', hl]; simp⟩,
      gframeO_trans hg hg', spent_trans hsp hsp'⟩

theorem resMU_after {Q : α → Prop} {s t : Spec.St} {g g₁ : St} (hsf : SFrameO s.toCore t.toCore)
    (hg : GFrameO g g₁) (hsp : Spent sf s t g g₁) {sr : Except Spec.Stop Spec.Val × Spec.St} {r : Except Stop α × St}
    (h : ResMU sf Q t g₁ sr r) : ResMU sf Q s g sr r := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOKO_trans hg h
    | ret => exact h.elim
    | _ => trivial
  · obtain ⟨a, g', hr, hq, hsf', ho, hg', hsp'⟩ := h
    exact ⟨a, g', hr, hq, sframeO_trans hsf hsf', ho, gframeO_trans hg hg', spent_trans hsp hsp'⟩

theorem resMU_withEnv {Q : α → Prop} {s : Spec.St} {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop α × St} (env : Env) (h : ResMU sf Q s g sr r) : ResMU sf (· = env) s g sr (withEnv env r) := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => obtain ⟨pv, g', rfl, rest⟩ := h; exact ⟨pv, g', rfl, rest⟩
    | ret => exact h.elim
    | _ => trivial
  · obtain ⟨a, g', rfl, -, rest⟩ := h
    exact ⟨env, g', rfl, rfl, rest⟩

theorem resM_of_resMU {pr : Bool} {κ : String → Option Kind} {s : Spec.St} {g : St} {env : Env}
    (hi : Inv3 cx P sg κ s.toCore g env) (hf : pr = true → importOf cx env "fmt" = some "fmt")
    {sr : Except Spec.Stop Spec.Val × Spec.St} {r : Except Stop Env × St}
    (h : ResMU sg.S (· = env) s g sr r) : ResM cx P sg pr κ s g sr r := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e <;> first | trivial | exact h
  · obtain ⟨a, g', hr, rfl, hsf, ho, hg, hsp⟩ := h
    obtain ⟨hl, hgl⟩ := sframeO_parts hsf
    exact ⟨a, g', hr, inv3_frameO hi hsf hg ho, hf, hsf.1, hgl, ⟨[], by simp [hl]⟩, hg, hsp⟩

end ResLemmas

/-! ## `main`'s statements -/

section MainSim

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (pr : Bool)

/-- A statement of `main`, at galaspec depth `d` and GoCore depth from `K * d` on, where
    `pr` holds if it prints and the file imports `fmt` if `pr` holds. -/
def MStmtSim (d : Nat) : Prop :=
  ∀ κ st κ' l, lowerM K sg κ st = some (κ', l) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsM st = true → pr = true) → (pr = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → sg.S * s.steps ≤ g.steps → ∀ N, K * d ≤ N →
      ResM cx P sg pr κ' s g ((Spec.eval ds d st).run.run s) ((execStmt cx N env l).run.run g)

/-- A list of `main`'s statements, from `K * d + 1` on. -/
def MListSim (d : Nat) : Prop :=
  ∀ κ ss κ' ls, lowerMs K sg κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsMs ss = true → pr = true) → (pr = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 1 ≤ N →
      ResM cx P sg pr κ' s g ((Spec.evalBlock ds d ss).run.run s) ((execStmts cx N env ls).run.run g)

/-- A block of `main`, from `K * (d - 1) + 2` on. -/
def MBlockSim (d : Nat) : Prop :=
  ∀ κ ss κ' ls, lowerMs K sg κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsMs ss = true → pr = true) → (pr = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 2 ≤ N + K →
      ResMU sg.S (fun _ => True) s g ((Spec.eval ds d (.block ss)).run.run s) ((execBlock cx N env ls).run.run g)

/-- An `if` of `main`. -/
def MIfSim (d : Nat) : Prop :=
  ∀ κ c a els κ' l, lowerM K sg κ (.ifStmt c a els) = some (κ', l) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsM (.ifStmt c a els) = true → pr = true) →
    (pr = true → importOf cx env "fmt" = some "fmt") → Spec.lookup s.globals "Println" = none →
    sg.S * s.steps ≤ g.steps → ∀ N, K * d ≤ N →
      ResMU sg.S (· = env) s g ((Spec.eval ds d (.ifStmt c a els)).run.run s) ((execStmt cx N env l).run.run g)

theorem mstmt_zero : MStmtSim ds cx P K sg pr 0 := by
  intro κ st κ' l _ s g env _ _ _ _ _ N _
  rw [eval_zero]; trivial

theorem mblock_zero : MBlockSim ds cx P K sg pr 0 := by
  intro κ ss κ' ls _ s g env _ _ _ _ _ N _
  rw [eval_zero]; trivial

theorem mif_zero : MIfSim ds cx P K sg pr 0 := by
  intro κ c a els κ' l _ s g env _ _ _ _ _ N _
  rw [eval_zero]; trivial

/-- **A block of `main`**, from the statement lists one level down. -/
theorem mblock_succ (d : Nat) (ihL : MListSim ds cx P K sg pr d) : MBlockSim ds cx P K sg pr (d + 1) := by
  intro κ ss κ' ls hl s g env hi hp hf hG hsg N hN
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k =>
  rw [eval_block_run, tick_succ s k hs]
  simp only
  rw [execBlock_run]
  have h := ihL κ ss κ' ls hl { s with steps := k } g env.push (inv3_push cx P sg hi) hp
    (fun h => (importOf_push cx env "fmt").trans (hf h)) hG (by show sg.S * k ≤ g.steps; spent_omega) n
    (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.evalBlock ds d ss).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at h
  cases r with
  | error e =>
    cases e with
    | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h; rw [hg]; exact ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret v => exact h.elim
    | _ => trivial
  | ok v =>
    obtain ⟨env', g', hg, hinv, -, hh, hgl, ⟨pre, hl'⟩, hgf, hsp⟩ := h
    rw [hg]
    refine ⟨(), g', rfl, trivial, sframeO_mk hh ?_ hgl, hinv.inv.out, hgf, ?_⟩
    · show Spec.exitScope t.locals s.locals.length = s.locals
      rw [hl']; simp [Spec.exitScope]
    · spent_omega

/-- A list of `main`'s statements, from its statements. -/
theorem mlist_of (d : Nat) (ihS : MStmtSim ds cx P K sg pr d) : MListSim ds cx P K sg pr d := by
  intro κ ss
  induction ss generalizing κ with
  | nil =>
    intro κ' ls hl s g env hi _ hf _ hsg N hN
    simp only [lowerMs, Option.some.injEq, Prod.mk.injEq] at hl
    obtain ⟨rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
    rw [evalBlock_nil, execStmts_nil]
    exact ⟨env, g, rfl, hi, hf, pre_refl _, rfl, ⟨[], rfl⟩, gframeO_of (gframe_refl g), by simp only [Spent]; omega⟩
  | cons st rest ihl =>
    intro κ' ls hl s g env hi hp hf hG hsg N hN
    simp only [lowerMs, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq, Prod.mk.injEq] at hl
    obtain ⟨⟨κ₁, l⟩, hst, ⟨κ₂, ls'⟩, hrest, rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
    have hs := ihS κ st κ₁ l hst s g env hi (fun h => hp (by simp [printsMs, h])) hf hG hsg n (by omega)
    rw [execStmts_cons]
    have hstep : ∀ t, (Spec.eval ds d st).run.run s = t → ∀ (r' : Except Stop Env × St),
        (execStmt cx n env l).run.run g = r' →
        ResM cx P sg pr κ₂ s g (match t with
          | (.ok _, t') => (Spec.evalBlock ds d rest).run.run t'
          | (.error er, t') => (.error er, t'))
          (match r' with
          | (.ok env', g') => (execStmts cx (n + 1) env' ls').run.run g'
          | (.error e, g') => (.error e, g')) := by
      intro t ht r' hr'
      rw [ht] at hs; rw [hr'] at hs
      rcases t with ⟨rt, t⟩
      cases rt with
      | error e =>
        cases e with
        | panic => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hs; subst hg; exact ⟨pv, g', rfl, hp, ho, hgf⟩
        | ret v => exact hs.elim
        | _ => trivial
      | ok v =>
        obtain ⟨env', g', hg, hinv, hf', hh, hgl, ⟨pre, hl'⟩, hgf, hsp⟩ := hs
        subst hg
        exact resM_after hh hgl hgf hsp hl'
          (ihl κ₁ κ₂ ls' hrest t g' env' hinv (fun h => hp (by simp [printsMs, h])) hf' (by rw [hgl]; exact hG) (spent_le hsp hsg) (n + 1) hN)
    cases rest with
    | nil =>
      simp only [lowerMs, Option.some.injEq, Prod.mk.injEq] at hrest
      obtain ⟨rfl, rfl⟩ := hrest
      rw [evalBlock_one]
      have := hstep _ rfl _ rfl
      rcases hrt : (Spec.eval ds d st).run.run s with ⟨rt, t⟩
      rw [hrt] at this
      rcases hrg : (execStmt cx n env l).run.run g with ⟨rg, g'⟩
      rw [hrg] at this
      cases rt with
      | error e => cases rg <;> exact this
      | ok v =>
        cases rg with
        | error e =>
          simp only at this
          rw [evalBlock_nil] at this
          obtain ⟨_, _, h, _⟩ := this
          cases h
        | ok env' =>
          simp only at this
          rw [evalBlock_nil, execStmts_nil] at this
          exact this
    | cons st' rest' =>
      rw [evalBlock_cons]
      exact hstep _ rfl _ rfl

/-- **A declaration of `main`** (`decl_sim3`'s, the binding's name added to GoCore's scope). -/
theorem declM (d : Nat) (ihE : ExprSim ds cx P K sg d) (hK : 3 ≤ K) (κ κ' : String → Option Kind)
    (m : Spec.Mut) (x : String) (e : Spec.Expr) (l : Stmt)
    (hl : lowerS3 K sg none κ (.decl m [x] false none [e]) = some (κ', l)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hf : pr = true → importOf cx env "fmt" = some "fmt")
    (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ResM cx P sg pr κ' s g ((Spec.eval ds (d + 1) (.decl m [x] false none [e])).run.run s)
      ((execStmt cx N env l).run.run g) := by
  simp only [lowerS3] at hl
  split at hl
  · cases hl
  rename_i hxs
  simp only [not_or] at hxs
  obtain ⟨hx_, hxt, hxf⟩ := hxs
  simp only [Option.map_eq_some_iff, Prod.mk.injEq] at hl
  obtain ⟨⟨k, le⟩, hle, rfl, rfl⟩ := hl
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 3 := ⟨N - 3, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  rw [eval_decl_run ds d k' m x e s hs]
  have hE := ihE κ e k le hle { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) (n + 1)
    (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.eval ds d e).run.run { s with steps := k' } with ⟨r, t⟩
  rw [hr] at hE
  cases r with
  | error er =>
    cases er with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
      rw [execStmt_decl_err cx n env x le g g' _ hg]
      exact panOKO_of hi.inv.out ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hE.elim
    | _ => trivial
  | ok v =>
    obtain ⟨w, g', hg, hvw, -, hsf, hgf, hsp⟩ := hE
    rw [execStmt_decl_ok cx n env x le g g' w hg (kv_results hvw)]
    have hit := inv3_frame hi hsf hgf
    obtain ⟨b, hloc, -, hout, hheap⟩ := declSt_facts m x v t hx_ (kv_not_ref hvw)
    obtain ⟨hl1, hg1, -⟩ := sframe_parts hsf
    refine ⟨_, _, rfl, inv3_decl cx P sg hit m x hx_ hxt hxf v w k hvw, fun h => (importOf_bind cx env x _ "fmt").trans (hf h),
      pre_trans hsf.1 hheap, ?_, ⟨[(x, b)], by rw [hloc]; exact congrArg _ hl1⟩,
      gframeO_of (gframe_trans hgf (gframe_push _ _ _)), ?_⟩
    · show (declSt m x v t).globals = s.globals
      cases m <;> exact hg1
    · have : (declSt m x v t).steps = t.steps := by cases m <;> rfl
      simp only [Spent, SpentN] at hsp ⊢; simp only [declG] at *; rw [this]; simp at hsp ⊢; spent_omega

/-- **`Println(args)`**, its arguments one level down: the same text printed on both sides
    (`println_correct`). -/
theorem printM (d : Nat) (ihE : ExprSim ds cx P K sg d) (hK : 11 ≤ K) (hpd : PrintlnDs ds)
    (hpk : cx.pkgs.get? "fmt" = none) (κ κ' : String → Option Kind) (f : String) (args : List Spec.Expr) (l : Stmt)
    (hl : lowerM K sg κ (.call (.name f) args) = some (κ', l)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hp : printsM (.call (.name f) args) = true → pr = true)
    (hf : pr = true → importOf cx env "fmt" = some "fmt")
    (hG : Spec.lookup s.globals "Println" = none) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ResM cx P sg pr κ' s g ((Spec.eval ds (d + 1) (.call (.name f) args)).run.run s) ((execStmt cx N env l).run.run g) := by
  simp only [lowerM] at hl
  split at hl
  case isFalse => cases hl
  rename_i hc
  obtain ⟨rfl, hκp, hκf⟩ := hc
  simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq, Prod.mk.injEq] at hl
  obtain ⟨ks, hks, las, hlas, rfl, rfl⟩ := hl
  have hf' := hf (hp (by simp [printsM]))
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 5 := ⟨N - 5, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k =>
  have hres := resolve_println hpd (hi.closed "Println" hκp).1 hG
  rw [eval_println_run ds d k args s hs hres (lowerArgs_facts K sg κ ks args las hlas).1]
  rw [exec_print_run cx n env las g ((hi.closed "fmt" hκf).2 (by decide)) hf' hpk]
  have hA := args_sim ds cx P K sg d ihE κ ks args las hlas { s with steps := k } g env hi
    (by show sg.S * k ≤ g.steps; spent_omega) (n + 1) (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.evalList ds d args).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at hA
  cases r with
  | error er =>
    cases er with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hA
      rw [hg]
      exact panOKO_of hi.inv.out ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hA.elim
    | _ => trivial
  | ok vs =>
    obtain ⟨ws, g1, hg, hkr, hsf, hgf, hsp⟩ := hA
    rw [hg]
    simp only
    have hb := krel_brel (printKinds_base hks) hkr
    obtain ⟨txt, rr, htxt, hfc⟩ := println_correct ds cx (n + 2) (by rw [Nat.mul_succ] at hN; omega) g1 hb
    rw [print_tail_run ds hb htxt t, hfc]
    simp only
    have hit := inv3_frame hi hsf hgf
    obtain ⟨hl1, hg1, -⟩ := sframe_parts hsf
    refine ⟨env, _, rfl, inv3_frameO hit (sframeO_mk (pre_refl _) rfl rfl) (gframeO_out (gframeO_of (gframe_refl g1)) _)
      (by show t.out ++ txt = g1.out ++ txt; rw [hit.inv.out]), hf, hsf.1, hg1, ⟨[], by simpa using hl1⟩,
      gframeO_out (gframeO_of hgf) _, ?_⟩
    show g.steps + sg.S * t.steps ≤ g1.steps + sg.S * s.steps
    spent_omega

theorem lowerM_if {κ κ' : String → Option Kind} {c a : Spec.Expr} {els : Option Spec.Expr} {l : Stmt}
    (h : lowerM K sg κ (.ifStmt c a els) = some (κ', l)) :
    κ' = κ ∧ ∃ as lc κ₁ la le, a = .block as ∧ lowerC K sg κ c = some (.bool, lc) ∧
      lowerMs K sg κ as = some (κ₁, la) ∧ lowerElseM K sg κ els = some le ∧ l = .if_ none lc la le := by
  cases a with
  | block as =>
    simp only [lowerM] at h
    split at h
    · rename_i lc κ₁ la le hc ha he
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      exact ⟨rfl, as, lc, κ₁, la, le, rfl, hc, ha, he, rfl⟩
    · cases h
  | _ => simp [lowerM] at h

/-- **An `if` of `main`**, its condition and branches one level down. -/
theorem mif_succ (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihB : MBlockSim ds cx P K sg pr d)
    (ihI : MIfSim ds cx P K sg pr d) (hK : 3 ≤ K) : MIfSim ds cx P K sg pr (d + 1) := by
  intro κ c a els κ' l hl s g env hi hp hf hG hsg N hN
  obtain ⟨rfl, as, lc, κ₁, la, le, rfl, hlc, hla, hle, rfl⟩ := lowerM_if K sg hl
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 2 := ⟨N - 2, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k =>
  have hip := inv3_push cx P sg hi
  have hfp : pr = true → importOf cx env.push "fmt" = some "fmt" := fun h => (importOf_push cx env "fmt").trans (hf h)
  have hpa : printsMs as = true → pr = true := fun h => hp (by simp [printsM, h])
  have hE := ihE κ' c .bool lc hlc { s with steps := k } g env.push hip (by show sg.S * k ≤ g.steps; spent_omega) (n + 1)
    (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.eval ds d c).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at hE
  cases r with
  | error er =>
    rw [eval_ifStmt_err ds d k c _ els s t er hs hr]
    cases er with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
      rw [execStmt_if_err cx n env lc la le g g' _ hg]
      exact panOKO_of hi.inv.out ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hE.elim
    | _ => trivial
  | ok v =>
  obtain ⟨w, g', hg, hKV_hvw, -, hsf, hgf, hsp⟩ := hE
  obtain ⟨hvw, hkv⟩ := kv_vrel rfl hKV_hvw
  obtain ⟨b, ty, rfl, rfl, -⟩ := vrel_bool hvw hkv
  have hsf' : SFrameO s.toCore t.toCore := sframeO_of hsf
  have hgf' : GFrameO g g' := gframeO_of hgf
  have hsp' : Spent sg.S s t g g' := by spent_omega
  have hit : Inv3 cx P sg κ' t.toCore g' env.push := inv3_frame hip hsf hgf
  have hstg : sg.S * t.steps ≤ g'.steps := spent_le hsp.weak (by show sg.S * k ≤ g.steps; spent_omega)
  have hGt : Spec.lookup t.globals "Println" = none := by rw [(sframe_parts hsf).2.1]; exact hG
  cases els with
  | none =>
    simp only [lowerElseM, Option.some.injEq] at hle
    subst hle
    rw [eval_ifStmt_none ds d k c (.block as) b s t hs hr]
    cases b with
    | true =>
      rw [execStmt_if_true cx n env lc la none g g' ty hg]
      simp only [ite_true]
      have hb := ihB κ' as κ₁ la hla t g' env.push hit hpa hfp hGt hstg (n + 1) (by rw [Nat.mul_succ] at hN; omega)
      refine resMU_after hsf' hgf' hsp' ?_
      rcases hrb : (Spec.eval ds d (.block as)).run.run t with ⟨rb, tb⟩
      rw [hrb] at hb
      have := resMU_withEnv env hb
      cases rb with
      | ok => exact this
      | error e => exact this
    | false =>
      rw [execStmt_if_false cx n env lc la none g g' ty hg]
      simp only [Bool.false_eq_true, ite_false]
      exact ⟨env, g', rfl, rfl, hsf', hit.inv.out, hgf', hsp'⟩
  | some e =>
    rw [eval_ifStmt_some ds d k c (.block as) e b s t hs hr]
    refine resMU_after hsf' hgf' hsp' ?_
    cases b with
    | true =>
      rw [execStmt_if_true cx n env lc la _ g g' ty hg]
      exact resMU_withEnv env (ihB κ' as κ₁ la hla t g' env.push hit hpa hfp hGt hstg (n + 1)
        (by rw [Nat.mul_succ] at hN; omega))
    | false =>
      rw [execStmt_if_false cx n env lc la _ g g' ty hg]
      simp only [Bool.false_eq_true, ite_false]
      match e, hle with
      | .block bs, hle =>
        simp only [lowerElseM, Option.map_eq_some_iff] at hle
        obtain ⟨⟨κ₂, lb⟩, hlb, rfl⟩ := hle
        simp only
        rw [execStmt_block, withEnv_withEnv]
        exact resMU_withEnv env (ihB κ' bs κ₂ lb hlb t g' env.push hit (fun h => hp (by simp [printsM, printsElseM, h])) hfp hGt hstg n
          (by rw [Nat.mul_succ] at hN; omega))
      | .ifStmt c₂ a₂ els₂, hle =>
        simp only [lowerElseM, Option.map_eq_some_iff] at hle
        obtain ⟨⟨κ₂, l₂⟩, hl₂, rfl⟩ := hle
        simp only
        exact resMU_withEnv env (ihI κ' c₂ a₂ els₂ κ₂ l₂ hl₂ t g' env.push hit
          (fun h => hp (by rw [printsM_ifBlock, printsElseM_if, h, Bool.or_true])) hfp hGt hstg (n + 1)
          (by rw [Nat.mul_succ] at hN; omega))
      | .lit _, hle | .name _, hle | .unary .., hle | .binary .., hle | .call .., hle
      | .select .., hle | .paren _, hle | .tuple _, hle | .ifExpr .., hle | .mtch .., hle
      | .ret _, hle | .assign .., hle | .incdec .., hle | .decl .., hle | .interp _, hle
      | .lambda .., hle | .named .., hle | .unsupported _, hle => simp [lowerElseM] at hle

/-- **A statement of `main`** at depth `d + 1`. -/
theorem mstmt_succ (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihB : MBlockSim ds cx P K sg pr (d + 1))
    (ihI : MIfSim ds cx P K sg pr (d + 1)) (hK : 11 ≤ K) (hpd : PrintlnDs ds) (hpk : cx.pkgs.get? "fmt" = none) :
    MStmtSim ds cx P K sg pr (d + 1) := by
  intro κ st κ' l hl s g env hi hp hf hG hsg N hN
  match st, hl with
  | .decl m [x] false none [e], hl =>
    exact declM ds cx P K sg pr d ihE (by omega) κ κ' m x e l hl s g env hi hf hsg N hN
  | .call (.name f) args, hl => exact printM ds cx P K sg pr d ihE hK hpd hpk κ κ' f args l hl s g env hi hp hf hG hsg N hN
  | .block ss, hl =>
    simp only [lowerM, Option.map_eq_some_iff, Prod.mk.injEq] at hl
    obtain ⟨⟨κ₁, lb⟩, hlb, rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
    rw [execStmt_block]
    exact resM_of_resMU hi hf (resMU_withEnv env
      (ihB κ ss κ₁ lb hlb s g env hi (fun h => hp (by simp [printsM, h])) hf hG hsg n (by rw [Nat.mul_succ] at hN ⊢; omega)))
  | .ifStmt c a els, hl =>
    have hκ : κ' = κ := (lowerM_if K sg hl).1
    subst hκ
    exact resM_of_resMU hi hf (ihI κ' c a els _ l hl s g env hi hp hf hG hsg N hN)
  | .call (.lit _) _, hl | .call (.unary ..) _, hl | .call (.binary ..) _, hl | .call (.call ..) _, hl
  | .call (.select ..) _, hl | .call (.paren _) _, hl | .call (.tuple _) _, hl | .call (.ifExpr ..) _, hl
  | .call (.mtch ..) _, hl | .call (.ret _) _, hl | .call (.assign ..) _, hl | .call (.incdec ..) _, hl
  | .call (.decl ..) _, hl | .call (.interp _) _, hl | .call (.lambda ..) _, hl | .call (.named ..) _, hl
  | .call (.unsupported _) _, hl | .call (.block _) _, hl | .call (.ifStmt ..) _, hl
  | .decl _ [] _ _ _, hl | .decl _ (_ :: _ :: _) _ _ _, hl | .decl _ [_] true _ _, hl
  | .decl _ [_] false (some _) _, hl | .decl _ [_] false none [], hl
  | .decl _ [_] false none (_ :: _ :: _), hl | .ret _, hl
  | .lit _, hl | .name _, hl | .unary .., hl | .binary .., hl | .select .., hl
  | .paren _, hl | .tuple _, hl | .ifExpr .., hl | .mtch .., hl | .assign .., hl
  | .incdec .., hl | .interp _, hl | .lambda .., hl | .named .., hl | .unsupported _, hl =>
    simp [lowerM] at hl

/-- **`main`'s statements at every depth.** -/
theorem mainSim_all (hF : FunRel K sg ds cx P) (hK : 11 ≤ K) (hpd : PrintlnDs ds) (hpk : cx.pkgs.get? "fmt" = none) :
    ∀ d, MStmtSim ds cx P K sg pr d ∧ MListSim ds cx P K sg pr d ∧ MBlockSim ds cx P K sg pr d ∧
      MIfSim ds cx P K sg pr d
  | 0 => ⟨mstmt_zero ds cx P K sg pr, mlist_of ds cx P K sg pr 0 (mstmt_zero ds cx P K sg pr),
      mblock_zero ds cx P K sg pr, mif_zero ds cx P K sg pr⟩
  | d + 1 => by
    obtain ⟨_, hL, hB, hI⟩ := mainSim_all hF hK hpd hpk d
    have hE := (sim3_all ds cx P K sg hF hK d).1 d (Nat.le_refl _)
    have hB1 := mblock_succ ds cx P K sg pr d hL
    have hI1 := mif_succ ds cx P K sg pr d hE hB hI (by omega)
    have hS1 := mstmt_succ ds cx P K sg pr d hE hB1 hI1 hK hpd hpk
    exact ⟨hS1, mlist_of ds cx P K sg pr (d + 1) hS1, hB1, hI1⟩

end MainSim

/-! ## `main`'s body -/

/-- **`main`'s run, galaspec's and GoCore's, agree**: ending normally, with equal outputs;
    or with the same panic, with equal outputs. GoCore's state is framed as `main`'s code
    leaves it (`GFrameO`: cells, types and closures added, the output changed, deferred calls
    and the rest as they were), and GoCore spends no more steps (`Spent`). `main` never
    `return`s a value. Nothing is claimed when galaspec runs out of fuel or stops `stuck` or
    `unsupported`. -/
def MainRes (sf : Nat) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop Env × St → Prop
  | (.ok _, s'), r => ∃ env' g', r = (.ok env', g') ∧ s'.out = g'.out ∧ GFrameO g g' ∧ Spent sf s s' g g'
  | (.error (.panic pc m), s'), r => PanOKO g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

section Main
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **M5, step 5a1: `main`.** `main`'s body as `lowerMain` lowers it (step 3's statements,
    calls of the lowered functions in their expressions, and `Println` of `int`, `bool` and
    `string` values as `fmt.Println`), run by galaspec from a state related to GoCore's
    (`Inv3`, no local) with no more steps than GoCore has, and by GoCore at every depth
    from `K * d + 1` on, in a file that imports `fmt` (a package the program does not
    hold) if `main` prints: wherever galaspec's run ends normally, GoCore's does, with equal outputs;
    wherever galaspec panics, GoCore panics the same way (`PanicRel`), with equal outputs;
    GoCore spends no more steps. The text each `Println` prints is the same on both sides
    by `println_correct`, which relates GoCore's model of `fmt` (trusted, tested against
    `go run`) to galaspec's `Println`. `Println` names galaspec's builtin: no function,
    struct or case (`lowerMain` checks) and no package-level variable is named so. -/
theorem main_correct (hF : FunRel K sg ds cx P) (hK : 11 ≤ K) (hpk : cx.pkgs.get? "fmt" = none)
    (F : Spec.Func) (lb : List Stmt) (hl : lowerMain K ds sg F = some lb) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg (fun _ => none) s.toCore g env) (hf : mainPrints F = true → importOf cx env "fmt" = some "fmt")
    (hG : Spec.lookup s.globals "Println" = none) (hsg : sg.S * s.steps ≤ g.steps) (d : Nat) :
    ∀ N ≥ K * d + 1, MainRes sg.S s g ((Spec.eval ds d F.body).run.run s) ((execStmts cx N env lb).run.run g) := by
  intro N hN
  unfold lowerMain at hl
  split at hl
  case isFalse => cases hl
  rename_i hc
  obtain ⟨-, -, hpd⟩ := hc
  split at hl
  case h_2 => cases hl
  rename_i ss hb
  split at hl
  case h_2 => cases hl
  rename_i κ' lb' hss
  split at hl
  case isFalse => cases hl
  cases hl
  rw [hb]
  cases d with
  | zero => rw [eval_zero]; trivial
  | succ d =>
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k =>
  rw [eval_block_run, tick_succ s k hs]
  simp only
  have h := (mainSim_all ds cx P K sg (mainPrints F) hF hK hpd hpk d).2.1 _ ss κ' lb hss { s with steps := k } g env hi
    (fun h => by simp [mainPrints, hb, h]) hf hG
    (by show sg.S * k ≤ g.steps; spent_omega) N (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.evalBlock ds d ss).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at h
  cases r with
  | error e =>
    cases e with
    | panic => exact h
    | ret => exact h.elim
    | _ => trivial
  | ok v =>
    obtain ⟨env', g', hg, hinv, -, -, -, -, hgf, hsp⟩ := h
    exact ⟨env', g', hg, hinv.inv.out, hgf, by show g.steps + sg.S * t.steps ≤ g'.steps + sg.S * s.steps; spent_omega⟩

end Main

end Gala.M5
