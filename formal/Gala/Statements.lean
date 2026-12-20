/-
  # The statements of the required theorems

  Each theorem that COVERAGE.md calls proved (`requiredTheorems` in
  `scripts/ProofCheck.lean`, `REQUIRED_THEOREMS` in `BUILD.bazel`) is restated here in
  full, as a theorem of its own whose proof is the original. Changing a theorem's
  statement then fails the build until this file changes too, so the change shows in
  review. The proof check covers these theorems like any other (complete proofs, standard
  axioms only), and `tools/check_repo_policy.sh` checks that every required theorem is
  restated here.

  What this pins is the text of each statement. A definition a statement mentions (such
  as `cellsMutable`) is not pinned: changing it changes what the theorem means.
-/
import Gala.Theorems
import Gala.Gala2Lean.Theorems
import Gala.Fuel
import Gala.Defaults
import Gala.Order
import Gala.Alpha
import Gala.AlphaStep
import Gala.AlphaEval
import Gala.AlphaProg
import Gala.M5.Expr
import Gala.M5.StmtOrder
import Gala.M5.IifeInst
import Gala.M5.LoopInst
import Gala.M5.GoFuelInst
import Gala.M5.ProgInst
import Gala.M5.DivInst
import Gala.M5.StructInst
import Gala.M5.SealedInst
import Gala.M5.MatchInst
import Gala.M5.GuardInst
import Gala.M5.LitInst
import Gala.M5.RetMatchInst
import Gala.M5.MainInst
import Gala.M5.ProgramInst
import Gala.M5.InterpInst
import Gala.M5.ResolveInst
import Gala.M6.ValidateInst
import Gala.M6.FoldInst
import Gala.M6.InitCheckInst
import Gala.M6.StdRoute
import Gala.M6.StdRouteInst

namespace Gala.Statements

open Gala.Spec in
theorem capturedEnv_captured : ∀ (ρ : Env), cellsMutable ρ → capturedEnv (captured ρ) = ρ :=
  Gala.Spec.capturedEnv_captured

open Gala.Spec in
theorem defaultFrame_other : ∀ (earlier : List (String × Val)) (x : String),
    x ∉ earlier.map (·.1) → lookup (defaultFrame earlier) x = none :=
  Gala.Spec.defaultFrame_other

open Gala.Spec in
theorem defaultFrame_last : ∀ (earlier : List (String × Val)) (x : String) (v : Val),
    x ≠ "_" → lookup (defaultFrame (earlier ++ [(x, v)])) x = some ⟨v, false⟩ :=
  Gala.Spec.defaultFrame_last

open Gala.Gala2Lean.Examples.Match Gala.Gen in
theorem eval_total : ∀ (e : Expr) (s : _gala_St),
    (eval e).run.run s = some (.ok (denote e), s) :=
  Gala.Gala2Lean.Examples.Match.eval_total

open Gala.Spec in
theorem run_fuel_adequate : ∀ (p : Program) (n m : Nat), n ≤ m → (run p n).1 ≠ .fuel →
    run p m = run p n :=
  Gala.Spec.run_fuel_adequate

open Gala.Spec in
theorem defaultFrame_lookup : ∀ (earlier : List (String × Val)) (x : String),
    lookup (defaultFrame earlier) x =
      if x = "_" then none else (earlier.reverse.lookup x).map (⟨·, false⟩) :=
  Gala.Spec.defaultFrame_lookup

open Gala.Spec in
theorem bindDefaults_callerLocals : ∀ (ds : Decls) (d : Nat) (names : List String)
    (tys : List (Option Ty)) (dflts : List (Option Expr)) (fieldScope : Bool)
    (given : List (Nat × Val)) (s : St) (l : Env),
    let a := (bindDefaults ds d names tys dflts fieldScope given).run.run s
    let b := (bindDefaults ds d names tys dflts fieldScope given).run.run { s with locals := l }
    a.1 = b.1 ∧ { a.2 with locals := [] } = { b.2 with locals := [] } ∧
      ∀ v, a.1 = .ok v → a.2.locals = s.locals ∧ b.2.locals = l :=
  Gala.Spec.bindDefaults_callerLocals

open Gala.Spec in
theorem evalList_acts : ∀ (ds : Decls) (d : Nat) (es : List Expr) (ps : List (Eff Val)),
    es.length = ps.length → (∀ e p, (e, p) ∈ es.zip ps → Acts (eval ds d e) p) →
    Acts (evalList ds d es) (Eff.seq ps) :=
  Gala.Spec.evalList_acts

open Gala.Spec in
theorem eval_and_acts : ∀ (ds : Decls) (d : Nat) (l r : Expr) (pl pr : Eff Val),
    Acts (eval ds d l) pl → Acts (eval ds d r) pr →
    Acts (eval ds (d + 1) (.binary "&&" l r))
      (Eff.tick.bind fun _ => pl.bind fun a => (Eff.ofH (asBool a)).bind fun b =>
        if b then pr.bind fun c => (Eff.ofH (asBool c)).bind fun b' => Eff.pure (.bool b')
        else Eff.pure (.bool false)) :=
  Gala.Spec.eval_and_acts

open Gala.Spec in
theorem eval_or_acts : ∀ (ds : Decls) (d : Nat) (l r : Expr) (pl pr : Eff Val),
    Acts (eval ds d l) pl → Acts (eval ds d r) pr →
    Acts (eval ds (d + 1) (.binary "||" l r))
      (Eff.tick.bind fun _ => pl.bind fun a => (Eff.ofH (asBool a)).bind fun b =>
        if b then Eff.pure (.bool true)
        else pr.bind fun c => (Eff.ofH (asBool c)).bind fun b' => Eff.pure (.bool b')) :=
  Gala.Spec.eval_or_acts

open Gala.Spec in
theorem argSlots_eq : ∀ (names : List String) (args : List Expr) (slots : List Nat),
    argSlots names args = .ok slots → slots = args.zipIdx.map (slotOf names) :=
  Gala.Spec.argSlots_eq

open Gala.Spec in
theorem bindArgs_acts : ∀ (ds : Decls) (d : Nat) (names : List String) (tys : List (Option Ty))
    (dflts : List (Option Expr)) (fs : Bool) (args : List Expr) (slots : List Nat)
    (ps : List (Eff Val)) (pd : Nat → Env → Eff Val),
    argSlots names args = .ok slots →
    (∀ a j, (a, j) ∈ args.zip slots → ∀ (locals : Env) (c : Core),
      (byNameOk ds locals (tys.getD j none) (unnamed a)).run.run c = (.ok true, c)) →
    args.length = ps.length →
    (∀ a p, (a, p) ∈ args.zip ps → Acts (eval ds d (unnamed a)) p) →
    (∀ j, j < names.length → j ∉ slots → ∃ e, dflts.getD j none = some e ∧
      (∀ frame, Acts (runIn ds d frame e) (pd j frame)) ∧
      (∀ frame (c : Core), (byNameOk ds frame (tys.getD j none) e).run.run c = (.ok true, c))) →
    Acts (bindArgs ds d names tys dflts fs args)
      ((Eff.seq ps).bind fun vs =>
        Eff.foldlM (defaultStep names fs (slots.zip vs) pd) names.zipIdx []) :=
  Gala.Spec.bindArgs_acts

open Gala.Spec in
theorem eval_compound_acts : ∀ (ds : Decls) (d : Nat) (op : String) (t x : Expr) (px : Eff Val),
    op ≠ "=" → Acts (eval ds d x) px →
    Acts (eval ds (d + 1) (.assign op [t] [x])) (compoundEff ds op t px) :=
  Gala.Spec.eval_compound_acts

open Gala.Spec in
theorem compound_eff : ∀ (ds : Decls) (op : String) (t : Expr) (px : Eff Val) (c : Core)
    (x₀ v w : Val),
    (readPlace ds t).run.run c = (.ok x₀, c) → px.res c = .ok v →
    (binop (compoundOp op) x₀ v).run.run (px.eff c) = (.ok w, px.eff c) →
    (compoundEff ds op t px).eff c = ((assignTo ds t w).run.run (px.eff c)).2 ∧
      (compoundEff ds op t px).res c =
        (((assignTo ds t w).run.run (px.eff c)).1.map fun _ => Val.unit) :=
  Gala.Spec.compound_eff

open Gala.Spec in
theorem matchPats_stops : ∀ (ds : Decls) (locals globals : Env) (ps₁ ps₂ : List Pat)
    (vs₁ vs₂ : List Val), ps₁.length = vs₁.length → ∀ (c c' : Core),
    (matchPats ds locals globals ps₁ vs₁).run.run c = (.ok none, c') →
    (matchPats ds locals globals (ps₁ ++ ps₂) (vs₁ ++ vs₂)).run.run c = (.ok none, c') :=
  Gala.Spec.matchPats_stops

open Gala.Spec in
theorem evalCases_nomatch : ∀ (ds : Decls) (d : Nat) (v : Val) (p : Pat) (g : Option Expr)
    (b : Expr) (rest : List (Pat × Option Expr × Expr)) (s : St),
    ((matchPat ds s.locals s.globals p v).run.run s.toCore).1 = .ok none →
    (evalCases ds d v ((p, g, b) :: rest)).run.run s = (evalCases ds d v rest).run.run s :=
  Gala.Spec.evalCases_nomatch

open Gala.Spec in
theorem evalCases_guard_false : ∀ (ds : Decls) (d : Nat) (v : Val) (p : Pat) (ge b : Expr)
    (rest : List (Pat × Option Expr × Expr)) (s : St) (bs : List (String × Val)) (pg : Eff Val),
    ((matchPat ds s.locals s.globals p v).run.run s.toCore).1 = .ok (some bs) →
    Acts (eval ds d ge) pg →
    pg.res { s.toCore with locals := pushed bs s.locals } = .ok (.bool false) →
    (pg.eff { s.toCore with locals := pushed bs s.locals }).locals = pushed bs s.locals →
    pg.cost { s.toCore with locals := pushed bs s.locals } ≤ s.steps →
    (evalCases ds d v ((p, some ge, b) :: rest)).run.run s =
      (evalCases ds d v rest).run.run
        ⟨{ pg.eff { s.toCore with locals := pushed bs s.locals } with locals := s.locals },
         s.steps - pg.cost { s.toCore with locals := pushed bs s.locals }⟩ :=
  Gala.Spec.evalCases_guard_false

open Gala.Spec in
theorem evalCases_guard_true : ∀ (ds : Decls) (d : Nat) (v : Val) (p : Pat) (ge b : Expr)
    (rest : List (Pat × Option Expr × Expr)) (s : St) (bs : List (String × Val))
    (pg pb : Eff Val),
    ((matchPat ds s.locals s.globals p v).run.run s.toCore).1 = .ok (some bs) →
    Acts (eval ds d ge) pg → Acts (eval ds d b) pb →
    pg.res { s.toCore with locals := pushed bs s.locals } = .ok (.bool true) →
    pg.cost { s.toCore with locals := pushed bs s.locals } +
      pb.cost (pg.eff { s.toCore with locals := pushed bs s.locals }) ≤ s.steps →
    let cg := pg.eff { s.toCore with locals := pushed bs s.locals }
    let n := s.steps - pg.cost { s.toCore with locals := pushed bs s.locals } - pb.cost cg
    (evalCases ds d v ((p, some ge, b) :: rest)).run.run s =
      match pb.res cg with
      | .ok r => (.ok r, ⟨{ pb.eff cg with locals := exitScope (pb.eff cg).locals s.locals.length }, n⟩)
      | .error e => (.error e, ⟨pb.eff cg, n⟩) :=
  Gala.Spec.evalCases_guard_true

open Gala.Spec in
theorem evalCases_match : ∀ (ds : Decls) (d : Nat) (v : Val) (p : Pat) (b : Expr)
    (rest : List (Pat × Option Expr × Expr)) (s : St) (bs : List (String × Val)) (pb : Eff Val),
    ((matchPat ds s.locals s.globals p v).run.run s.toCore).1 = .ok (some bs) →
    Acts (eval ds d b) pb →
    pb.cost { s.toCore with locals := pushed bs s.locals } ≤ s.steps →
    let cb := { s.toCore with locals := pushed bs s.locals }
    let n := s.steps - pb.cost cb
    (evalCases ds d v ((p, none, b) :: rest)).run.run s =
      match pb.res cb with
      | .ok r => (.ok r, ⟨{ pb.eff cb with locals := exitScope (pb.eff cb).locals s.locals.length }, n⟩)
      | .error e => (.error e, ⟨pb.eff cb, n⟩) :=
  Gala.Spec.evalCases_match

open Gala.Spec in
theorem evalCases_nil : ∀ (ds : Decls) (d : Nat) (v : Val) (s : St),
    (evalCases ds d v []).run.run s = (.error (.panic .match_ "no match arm matched"), s) :=
  Gala.Spec.evalCases_nil

open Gala.Spec in
theorem eval_binary_acts : ∀ (ds : Decls) (d : Nat) (op : String) (l r : Expr) (pl pr : Eff Val),
    op ≠ "&&" → op ≠ "||" → Acts (eval ds d l) pl → Acts (eval ds d r) pr →
    Acts (eval ds (d + 1) (.binary op l r))
      (Eff.tick.bind fun _ => pl.bind fun a => pr.bind fun b => Eff.ofH (binop op a b)) :=
  Gala.Spec.eval_binary_acts

open Gala.Spec in
theorem eval_tuple_acts : ∀ (ds : Decls) (d : Nat) (es : List Expr) (ps : List (Eff Val)),
    es.length = ps.length → (∀ e p, (e, p) ∈ es.zip ps → Acts (eval ds d e) p) →
    Acts (eval ds (d + 1) (.tuple es))
      (Eff.tick.bind fun _ => (Eff.seq ps).bind fun vs => Eff.pure (.tuple vs)) :=
  Gala.Spec.eval_tuple_acts

open Gala.Spec in
theorem eval_interp_acts : ∀ (ds : Decls) (d : Nat) (es : List Expr) (ps : List (Eff Val)),
    es.length = ps.length → (∀ e p, (e, p) ∈ es.zip ps → Acts (eval ds d e) p) →
    Acts (eval ds (d + 1) (.interp es))
      (Eff.tick.bind fun _ => (Eff.seq ps).bind fun vs => (Eff.ofH (printable ds vs)).bind
        fun _ => (Eff.ofH (printed (Print.interp ds vs) ds)).bind fun t => Eff.pure (.str t)) :=
  Gala.Spec.eval_interp_acts

open Gala.Spec in
theorem bindDefaults_acts : ∀ (ds : Decls) (d : Nat) (names : List String)
    (tys : List (Option Ty)) (dflts : List (Option Expr)) (fs : Bool) (gvn : List (Nat × Val))
    (pd : Nat → Env → Eff Val),
    (∀ j, j < names.length → gvn.lookup j = none → ∃ e, dflts.getD j none = some e ∧
      (∀ frame, Acts (runIn ds d frame e) (pd j frame)) ∧
      (∀ frame (c : Core), (byNameOk ds frame (tys.getD j none) e).run.run c = (.ok true, c))) →
    Acts (bindDefaults ds d names tys dflts fs gvn)
      (Eff.foldlM (defaultStep names fs gvn pd) names.zipIdx []) :=
  Gala.Spec.bindDefaults_acts

open Gala.Spec in
theorem matchPats_append : ∀ (ds : Decls) (locals globals : Env) (ps₁ ps₂ : List Pat)
    (vs₁ vs₂ : List Val), ps₁.length = vs₁.length →
    matchPats ds locals globals (ps₁ ++ ps₂) (vs₁ ++ vs₂) =
      matchThen ds locals globals ps₁ ps₂ vs₁ vs₂ :=
  Gala.Spec.matchPats_append

open Gala.Spec in
theorem lookup_rel : ∀ {pkg : List String} {pm : String → Ren} {Γ : Ren} {ρ ρ' : Env}
    {x x' : String}, EnvR pkg pm Γ ρ ρ' → NameR Γ x x' →
    OptBindR pkg pm (lookup ρ x) (lookup ρ' x') :=
  Gala.Spec.lookup_rel

open Gala.Spec in
theorem resolve_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {Γ : Ren}
    {l l' g g' : Env} {x x' : String}, DeclsR pkg pm ds ds' → EnvR pkg pm Γ l l' →
    GlobR pkg pm g g' → NameR Γ x x' →
    RefR pkg pm (resolve ds l g x) (resolve ds' l' g' x') :=
  Gala.Spec.resolve_rel

open Gala.Spec in
theorem matchPat_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {Γ : Ren}
    {c c' : Core} {p p' : Pat} {ss : List Slot} {v v' : Val},
    DeclsR pkg pm ds ds' → CoreR pkg pm Γ c c' → PatR pkg Γ p p' ss → ValR pkg pm v v' →
    ResR pkg pm (MatchR pkg pm ss) ((matchPat ds c.locals c.globals p v).run.run c).1
      ((matchPat ds' c'.locals c'.globals p' v').run.run c').1 :=
  Gala.Spec.matchPat_rel

open Gala.Spec in
theorem argSlots_rel : ∀ {pkg : List String} {pm : String → Ren} {Γ : Ren}
    {names names' : List String} {args args' : List Expr}, names.length = names'.length →
    names.Nodup ∧ names'.Nodup → ArgsR pkg pm (pairsOf names names') Γ args args' →
    ResR pkg pm Eq (argSlots names args) (argSlots names' args') :=
  Gala.Spec.argSlots_rel

open Gala.Spec in
theorem argSlots_same_rel : ∀ {pkg : List String} {pm : String → Ren} {Γ : Ren}
    (names : List String) {args args' : List Expr}, ArgsR pkg pm [] Γ args args' →
    ResR pkg pm Eq (argSlots names args) (argSlots names args') :=
  Gala.Spec.argSlots_same_rel

open Gala.Spec in
theorem byNameOk_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {Γ : Ren}
    {l l' : Env} {c c' : Core} {ty : Option Ty} {a a' : Expr},
    DeclsR pkg pm ds ds' → EnvR pkg pm Γ l l' → GlobR pkg pm c.globals c'.globals →
    HeapR pkg pm c.heap c'.heap → AlphaE pkg pm Γ a a' →
    ResR pkg pm Eq ((byNameOk ds l ty a).run.run c).1 ((byNameOk ds' l' ty a').run.run c').1 :=
  Gala.Spec.byNameOk_rel

open Gala.Spec in
theorem binop_rel : ∀ {pkg : List String} {pm : String → Ren} (op : String) {a a' b b' : Val}
    (c c' : Core), ValR pkg pm a a' → ValR pkg pm b b' →
    ResR pkg pm (ValR pkg pm) ((binop op a b).run.run c).1 ((binop op a' b').run.run c').1 :=
  Gala.Spec.binop_rel

open Gala.Spec in
theorem unop_rel : ∀ {pkg : List String} {pm : String → Ren} (op : String) {a a' : Val}
    (c c' : Core), ValR pkg pm a a' →
    ResR pkg pm (ValR pkg pm) ((unop op a).run.run c).1 ((unop op a').run.run c').1 :=
  Gala.Spec.unop_rel

open Gala.Spec in
theorem fmtVs_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls},
    SameLayout ds ds' → ∀ (m : Bool) {vs vs' : List Val}, ValsR pkg pm vs vs' →
    Print.fmtVs ds m vs = Print.fmtVs ds' m vs' :=
  Gala.Spec.fmtVs_rel

open Gala.Spec in
theorem getField_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {c c' : Core},
    SameLayout ds ds' → ∀ {v v' : Val} (f : String), ValR pkg pm v v' →
    ResR pkg pm (ValR pkg pm) ((getField ds v f).run.run c).1 ((getField ds' v' f).run.run c').1 :=
  Gala.Spec.getField_rel

open Gala.Spec in
theorem readPlace_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {Γ : Ren}
    {c c' : Core}, SameLayout ds ds' → CoreR pkg pm Γ c c' → ∀ {t t' : Expr},
    AlphaE pkg pm Γ t t' →
    ResR pkg pm (ValR pkg pm) ((readPlace ds t).run.run c).1 ((readPlace ds' t').run.run c').1 :=
  Gala.Spec.readPlace_rel

open Gala.Spec in
theorem assignTo_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {Γ : Ren},
    SameLayout ds ds' → ∀ {t t' : Expr} {v v' : Val} {c c' : Core}, CoreR pkg pm Γ c c' →
    AlphaE pkg pm Γ t t' → ValR pkg pm v v' →
    ResR pkg pm Eq ((assignTo ds t v).run.run c).1 ((assignTo ds' t' v').run.run c').1 ∧
      CoreR pkg pm Γ ((assignTo ds t v).run.run c).2 ((assignTo ds' t' v').run.run c').2 :=
  Gala.Spec.assignTo_rel

open Gala.Spec in
theorem pushAll_rel : ∀ {pkg : List String} {pm : String → Ren} (m : Bool)
    {bs bs' : List (String × Val)} {Γ : Ren} {c c' : Core},
    Fall2 (fun (a b : String × Val) => (a.1 = "_" ↔ b.1 = "_") ∧ ValR pkg pm a.2 b.2) bs bs' →
    CoreR pkg pm Γ c c' →
    ResR pkg pm Eq ((pushAll bs m).run.run c).1 ((pushAll bs' m).run.run c').1 ∧
      CoreR pkg pm (Γ.pushAll ((bs.map (·.1)).zip (bs'.map (·.1))))
        ((pushAll bs m).run.run c).2 ((pushAll bs' m).run.run c').2 :=
  Gala.Spec.pushAll_rel

open Gala.Spec in
theorem construct_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls},
    SameLayout ds ds' → ∀ (name : String) (fs : List Field) {vs vs' : List Val},
    ValsR pkg pm vs vs' → ∀ (c c' : Core),
    ResR pkg pm (ValsR pkg pm) ((construct ds name fs vs).run.run c).1
      ((construct ds' name fs vs').run.run c').1 :=
  Gala.Spec.construct_rel

open Gala.Spec in
theorem emit_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {Γ : Ren},
    SameLayout ds ds' → ∀ (r : Print.P String) {c c' : Core}, CoreR pkg pm Γ c c' →
    ResR pkg pm Eq ((emit r ds).run.run c).1 ((emit r ds').run.run c').1 ∧
      CoreR pkg pm Γ ((emit r ds).run.run c).2 ((emit r ds').run.run c').2 :=
  Gala.Spec.emit_rel

open Gala.Spec in
theorem setField_rel : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls} {c c' : Core},
    SameLayout ds ds' → ∀ {v v' x x' : Val} (f : String), ValR pkg pm v v' → ValR pkg pm x x' →
    ResR pkg pm (ValR pkg pm) ((setField ds v f x).run.run c).1
      ((setField ds' v' f x').run.run c').1 :=
  Gala.Spec.setField_rel

open Gala.Spec in
theorem alloc_rel : ∀ {pkg : List String} {pm : String → Ren} {Γ : Ren} {c c' : Core}
    {v v' : Val}, CoreR pkg pm Γ c c' → ValR pkg pm v v' →
    ResR pkg pm (ValR pkg pm) ((alloc v).run.run c).1 ((alloc v').run.run c').1 ∧
      CoreR pkg pm Γ ((alloc v).run.run c).2 ((alloc v').run.run c').2 :=
  Gala.Spec.alloc_rel

open Gala.Spec in
theorem eval_alpha : ∀ {pkg : List String} {pm : String → Ren} {ds ds' : Decls},
    DeclsR pkg pm ds ds' → ∀ (d : Nat) {Γ : Ren} {e e' : Expr}, AlphaE pkg pm Γ e e' →
    RelM pkg pm Γ (· = Γ) (ValR pkg pm) (eval ds d e) (eval ds' d e') :=
  Gala.Spec.eval_alpha

open Gala.Spec in
theorem run_alpha : ∀ {pkg : List String} {pm : String → Ren} {p p' : Program},
    AlphaProgram pkg pm p p' → ∀ (n : Nat),
    OutcomeR (run p n).1 (run p' n).1 ∧ (run p n).2 = (run p' n).2 :=
  Gala.Spec.run_alpha

open Gala.Spec in
theorem alphaCheck_sound : ∀ {p p' : Program}, alphaCheck p p' = true →
    AlphaProgram (alphaPkg (collect p).1 (collect p).2) (alphaPm (collect p).1 (collect p').1) p p' :=
  Gala.Spec.alphaCheck_sound

open Gala.Spec in
theorem alphaCheck_run : ∀ {p p' : Program}, alphaCheck p p' = true → ∀ (n : Nat),
    OutcomeR (run p n).1 (run p' n).1 ∧ (run p n).2 = (run p' n).2 :=
  Gala.Spec.alphaCheck_run

open Gala.Spec Gala.M5 in
theorem eval_pure : ∀ (ds : Decls) (e : Expr) (d : Nat),
    Follows (fun c => Pure c.locals e) (eval ds d e) (pureEval ds e) :=
  Gala.M5.eval_pure

open Gala Gala.M5 in
theorem expr_correct : ∀ (ds : Spec.Decls) (cx : GoCore.Full.Ctx) (κ : String → Option Kind)
    (e : Spec.Expr) (k : Kind) (le : GoCore.Full.Expr), lowerE κ e = some (k, le) → NoConstOp e →
    ∀ (s : Spec.St) (g : GoCore.Full.St) (env : GoCore.Full.Env), LocRel κ s.toCore g.cells env →
      Predeclared cx env → ∀ (d : Nat),
      ((Spec.eval ds d e).run.run s).2.toCore = s.toCore ∧
      ∀ N ≥ gdepth e, ERel k g (isLitE e) ((Spec.eval ds d e).run.run s).1
        ((GoCore.Full.evalExpr cx N env le).run.run g) :=
  Gala.M5.expr_correct

open Gala Gala.M5 in
theorem expr_correct_instance : ∀ (ds : Spec.Decls) (steps d : Nat),
    ((Spec.eval ds d instExpr).run.run { instCore with steps }).2.toCore = instCore ∧
    ∀ N ≥ gdepth instExpr, ERel .int instSt (isLitE instExpr)
      ((Spec.eval ds d instExpr).run.run { instCore with steps }).1
      ((GoCore.Full.evalExpr instCtx N instEnv (.binary "+" (.ident "x") (.intLit 1))).run.run instSt) :=
  Gala.M5.expr_correct_instance

open Gala Gala.M5 GoCore.Full in
theorem inst_bitwise :
    (["&", "|", "^", "&^"].all fun op =>
      (lowerE instKinds (.binary op (.name "x") (.lit (.int (-3))))).isSome) = true ∧
    ((pureEval default (.binary "&" (.name "x") (.lit (.int (-3))))).run.run instCore).1 =
      .ok (.int 5) ∧
    ((pureEval default (.binary "^" (.name "x") (.lit (.int (-3))))).run.run instCore).1 =
      .ok (.int (-8)) ∧
    ((pureEval default (.binary "|" (.name "x") (.lit (.int (-3))))).run.run instCore).1 =
      .ok (.int (-3)) ∧
    ((pureEval default (.binary "&^" (.name "x") (.lit (.int (-3))))).run.run instCore).1 =
      .ok (.int 0) ∧
    (evalExpr instCtx 8 instEnv (.binary "&" (.ident "x") (.unary "-" (.intLit 3)))).run.run instSt =
      (.ok (.int intTy 5), instSt) ∧
    (evalExpr instCtx 8 instEnv (.binary "|" (.ident "x") (.unary "-" (.intLit 3)))).run.run instSt =
      (.ok (.int intTy (-3)), instSt) ∧
    (evalExpr instCtx 8 instEnv (.binary "^" (.ident "x") (.unary "-" (.intLit 3)))).run.run instSt =
      (.ok (.int intTy (-8)), instSt) ∧
    (evalExpr instCtx 8 instEnv (.binary "&^" (.ident "x") (.unary "-" (.intLit 3)))).run.run instSt =
      (.ok (.int intTy 0), instSt) :=
  Gala.M5.inst_bitwise

open Gala Gala.M5 GoCore.Full in
theorem inst_shift :
    ((pureEval default (.binary "<<" (.name "x") (.name "x"))).run.run instCore).1 = .ok (.int 160) ∧
    (evalExpr instCtx 10 instEnv (.binary "<<" (.ident "x") (.ident "x"))).run.run instSt =
      (.ok (.int intTy 160), instSt) ∧
    ((pureEval default (.binary ">>" (.unary "-" (.name "x")) (.lit (.int 1)))).run.run instCore).1 =
      .ok (.int (-3)) ∧
    (evalExpr instCtx 10 instEnv (.binary ">>" (.unary "-" (.ident "x")) (.intLit 1))).run.run instSt =
      (.ok (.int intTy (-3)), instSt) ∧
    ((pureEval default (.binary "<<" (.name "x") (.lit (.int 64)))).run.run instCore).1 = .ok (.int 0) ∧
    (evalExpr instCtx 10 instEnv (.binary "<<" (.ident "x") (.intLit 64))).run.run instSt =
      (.ok (.int intTy 0), instSt) ∧
    ((pureEval default (.binary ">>" (.unary "-" (.name "x")) (.lit (.int 70)))).run.run instCore).1 =
      .ok (.int (-1)) ∧
    (evalExpr instCtx 10 instEnv (.binary ">>" (.unary "-" (.ident "x")) (.intLit 70))).run.run instSt =
      (.ok (.int intTy (-1)), instSt) ∧
    ((pureEval default (.binary "<<" (.name "x") (.unary "-" (.name "x")))).run.run instCore).1 =
      .error (.panic .other "runtime error: negative shift amount") ∧
    (evalExpr instCtx 10 instEnv (.binary "<<" (.ident "x") (.unary "-" (.ident "x")))).run.run instSt =
      (.error (.panic (.str .string "runtime error: negative shift amount") true), instSt) ∧
    (lowerE instKinds (.binary ">>" (.unary "-" (.name "x")) (.lit (.int 70)))).isSome ∧
    lowerE instKinds (.binary "<<" (.lit (.int 1)) (.name "x")) = none ∧
    lowerE instKinds (.binary "<<" (.name "x") (.lit (.int (-1)))) = none :=
  Gala.M5.inst_shift

open Gala Gala.M5 GoCore.Full in
theorem inst_strcmp :
    ((pureEval default (.binary "<" (.name "s") (.lit (.str "z")))).run.run strCore).1 = .ok (.bool false) ∧
    (evalExpr instCtx 10 strEnv (.binary "<" (.ident "s") (.strLit "z"))).run.run strSt =
      (.ok (.bool (.untyped .bool) false), strSt) ∧
    ((pureEval default (.binary ">" (.name "s") (.lit (.str "z")))).run.run strCore).1 = .ok (.bool true) ∧
    (evalExpr instCtx 10 strEnv (.binary ">" (.ident "s") (.strLit "z"))).run.run strSt =
      (.ok (.bool (.untyped .bool) true), strSt) ∧
    ((pureEval default (.binary "<=" (.lit (.str "a")) (.name "s"))).run.run strCore).1 = .ok (.bool true) ∧
    (evalExpr instCtx 10 strEnv (.binary "<=" (.strLit "a") (.ident "s"))).run.run strSt =
      (.ok (.bool (.untyped .bool) true), strSt) ∧
    ((pureEval default (.binary ">=" (.name "s") (.lit (.str "é")))).run.run strCore).1 = .ok (.bool true) ∧
    (evalExpr instCtx 10 strEnv (.binary ">=" (.ident "s") (.strLit "é"))).run.run strSt =
      (.ok (.bool (.untyped .bool) true), strSt) ∧
    (["<", "<=", ">", ">="].all fun op =>
      (lowerE strKinds (.binary op (.name "s") (.lit (.str "z")))).isSome) = true ∧
    (lowerE strKinds (.binary "<=" (.lit (.str "a")) (.name "s"))).isSome :=
  Gala.M5.inst_strcmp

open Gala Gala.M5 in
theorem stmts_correct : ∀ (ds : Spec.Decls) (cx : GoCore.Full.Ctx) (κ κ' : String → Option Kind)
    (ss : List Spec.Expr) (lss : List GoCore.Full.Stmt), lowerSs κ ss = some (κ', lss) →
    ∀ (s : Spec.St) (g : GoCore.Full.St) (env : GoCore.Full.Env), LocRel κ s.toCore g.cells env →
      s.out = g.out → Predeclared cx env → ∀ (d : Nat),
      ∀ N ≥ sdepthL ss, ResL cx κ' s.toCore g ((Spec.evalBlock ds d ss).run.run s)
        ((GoCore.Full.execStmts cx N env lss).run.run g) :=
  Gala.M5.stmts_correct

open Gala Gala.M5 in
theorem block_correct : ∀ (ds : Spec.Decls) (cx : GoCore.Full.Ctx) (κ κ' : String → Option Kind)
    (ss : List Spec.Expr) (lss : List GoCore.Full.Stmt), lowerSs κ ss = some (κ', lss) →
    ∀ (s : Spec.St) (g : GoCore.Full.St) (env : GoCore.Full.Env), LocRel κ s.toCore g.cells env →
      s.out = g.out → Predeclared cx env → ∀ (d : Nat),
      ∀ N ≥ sdepthL ss + 2, ResL cx κ s.toCore g ((Spec.eval ds d (.block ss)).run.run s)
        ((GoCore.Full.execStmt cx N env (.block lss)).run.run g) :=
  Gala.M5.block_correct

open Gala Gala.M5 in
theorem stmts_correct_instance : ∀ (ds : Spec.Decls) (steps d : Nat),
    ∀ N ≥ sdepthL instBody, ResL instCtx (upd instKinds "y" .int) instCore instSt
      ((Spec.evalBlock ds d instBody).run.run { instCore with steps })
      ((GoCore.Full.execStmts instCtx N instEnv instLowered).run.run instSt) :=
  Gala.M5.stmts_correct_instance

open Gala Gala.M5 in
theorem inst_gocore_ok : ∀ (N : Nat), N ≥ sdepthL instBody →
    ∃ v s', (Spec.evalBlock default 6 instBody).run.run { instCore with steps := 100 } = (.ok v, s') ∧
      ∃ env' g', (GoCore.Full.execStmts instCtx N instEnv instLowered).run.run instSt = (.ok env', g') ∧
        Inv instCtx (upd instKinds "y" .int) s'.toCore g' env' :=
  Gala.M5.inst_gocore_ok

open Gala Gala.M5 GoCore.Full Hoist in
theorem hSs_lowered : ∀ (κ κ' : String → Option Kind) (ss : List Spec.Expr) (lss : List Stmt),
    lowerSs κ ss = some (κ', lss) → ssNoShift lss = true → ∀ (s : Scope) (h : HState),
      (hSs s lss).run h = (lss, h) :=
  Gala.M5.hSs_lowered

open Gala Gala.M5 GoCore.Full in
theorem gc_runsStep2 : RunsStep2AsWritten Order.gc :=
  Gala.M5.gc_runsStep2

open Gala Gala.M5 GoCore.Full in
theorem leftToRight_runsStep2 : RunsStep2AsWritten Order.leftToRight :=
  Gala.M5.leftToRight_runsStep2

open Gala Gala.M5 GoCore.Full in
theorem calls_correct : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → ∀ (κ : String → Option Kind) (e : Spec.Expr) (k : Kind) (le : Expr),
    lowerC K sg κ e = some (k, le) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ (d : Nat),
    ∀ N ≥ K * d, ERes3 sg.S k (isLitE e) s g ((Spec.eval ds d e).run.run s) ((evalExpr cx N env le).run.run g) :=
  Gala.M5.calls_correct

open Gala Gala.M5 GoCore.Full in
theorem body_correct : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → ∀ (F : Spec.Func) (xks : List (String × Kind)) (ρ : Kind) (lb : List Stmt),
    sigOf sg.st sg.se F = some (xks, ρ) → lowerBody K sg F = some lb → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg (paramKinds xks) s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ (d : Nat),
    ∀ N ≥ K * d + 3, ResB sg.S ρ s g ((Spec.eval ds d F.body).run.run s) ((execStmts cx N env lb).run.run g) :=
  Gala.M5.body_correct

open Gala Gala.M5 GoCore.Full in
theorem stmts3_correct : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → ∀ (ρ : Kind) (κ κ' : String → Option Kind) (ss : List Spec.Expr)
    (ls : List Stmt), lowerSs3 K sg ρ κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ (d : Nat),
    ∀ N ≥ K * d + 1, ResL3 cx P sg ρ κ' s g ((Spec.evalBlock ds d ss).run.run s)
      ((execStmts cx N env ls).run.run g) :=
  Gala.M5.stmts3_correct

open Gala Gala.M5 GoCore.Full in
theorem lowerBody_mono : ∀ {K K' : Nat} (sg : Sigs), K ≤ K' → ∀ (F : Spec.Func) (lb : List Stmt),
    lowerBody K sg F = some lb → lowerBody K' sg F = some lb :=
  Gala.M5.lowerBody_mono

open Gala Gala.M5 GoCore.Full in
theorem lowerFun_mono : ∀ {K K' : Nat} (sg : Sigs), K ≤ K' → ∀ (f : String) (F : Spec.Func) (lb : List Stmt),
    lowerFun K sg f F = some lb → lowerFun K' sg f F = some lb :=
  Gala.M5.lowerFun_mono

open Gala Gala.M5 GoCore.Full in
theorem lowerC_mono : ∀ {K K' : Nat} (sg : Sigs), K ≤ K' → ∀ (κ : String → Option Kind) (e : Spec.Expr)
    (r : Kind × Expr), lowerC K sg κ e = some r → lowerC K' sg κ e = some r :=
  Gala.M5.lowerC_mono

open Gala Gala.M5 GoCore.Full Hoist in
theorem canon_eq : ∀ (s : Scope) (top : Bool) (e : Expr), CC e → FitsE s e → scanE s top e = canon top e :=
  Gala.M5.canon_eq

open Gala Gala.M5 GoCore.Full Hoist in
theorem canonS_eq : ∀ (s : Scope) (top : Bool) (e : Expr), CS e → FitsE s e →
    noSlots (scanE s top e) = canon top e :=
  Gala.M5.canonS_eq

open Gala Gala.M5 GoCore.Full Hoist in
theorem triggers_noSlots : ∀ (l : List Ev), triggers (noSlots l) = triggers l :=
  Gala.M5.triggers_noSlots

open Gala Gala.M5 GoCore.Full in
theorem gc_runs3 : RunsAsWritten3 Order.gc :=
  Gala.M5.gc_runs3

open Gala Gala.M5 GoCore.Full in
theorem leftToRight_runs3 : RunsAsWritten3 Order.leftToRight :=
  Gala.M5.leftToRight_runs3

open Gala Gala.M5 GoCore.Full in
theorem calls_correct_instance : ∀ (steps d : Nat), steps ≤ 10 →
    ∀ N ≥ 11 * d, ERes3 1 .int (isLitE incCall) { incCore with steps } incSt
      ((Spec.eval incDs d incCall).run.run { incCore with steps })
      ((evalExpr incCtx N incEnv incCallG).run.run incSt) :=
  Gala.M5.calls_correct_instance

open Gala Gala.M5 GoCore.Full in
theorem inc_spec_ok : (Spec.eval incDs 4 incCall).run.run { incCore with steps := 10 } =
    (.ok (.int 6), { incCore with steps := 5 }) :=
  Gala.M5.inc_spec_ok

open Gala Gala.M5 GoCore.Full in
theorem inc_gocore_ok : ∀ (N : Nat), N ≥ 44 →
    ∃ w g', (evalExpr incCtx N incEnv incCallG).run.run incSt = (.ok w, g') ∧ VRel (.int 6) w :=
  Gala.M5.inc_gocore_ok

open Gala Gala.M5 GoCore.Full in
theorem kv_vrel : ∀ {k : Kind} {v : Spec.Val} {w : Val}, k.base = true → KV k v w → VRel v w ∧ valKind v = some k :=
  Gala.M5.kv_vrel

open Gala Gala.M5 GoCore.Full in
theorem body_strict : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → ∀ (F : Spec.Func) (xks : List (String × Kind)) (ρ : Kind) (lb : List Stmt),
    sigOf sg.st sg.se F = some (xks, ρ) → lowerBody K sg F = some lb → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg (paramKinds xks) s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ (d : Nat) {v : Spec.Val} {s' : Spec.St},
    ((Spec.eval ds d F.body).run.run s = (.ok v, s') ∨ (Spec.eval ds d F.body).run.run s = (.error (.ret v), s')) →
    ∀ N ≥ K * d + 3, ∃ w g', (execStmts cx N env lb).run.run g = (.error (.ret [w]), g') ∧ KV ρ v w ∧
      g.steps + sg.S * s'.steps + 1 ≤ g'.steps + sg.S * s.steps :=
  Gala.M5.body_strict

/-! The step factor at `S = 1` (step 4b1): the counts above are step 4a's word for word. -/

open Gala Gala.M5 GoCore.Full in
theorem spent_one : ∀ {s s' : Spec.St} {g g' : St},
    Spent 1 s s' g g' ↔ g.steps + s'.steps ≤ g'.steps + s.steps :=
  Gala.M5.spent_one

open Gala Gala.M5 GoCore.Full in
theorem spentN_one : ∀ {j : Nat} {s s' : Spec.St} {g g' : St},
    SpentN 1 j s s' g g' ↔ g.steps + s'.steps + j ≤ g'.steps + s.steps :=
  Gala.M5.spentN_one

open Gala Gala.M5 GoCore.Full in
theorem calls_correct_one : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → sg.S = 1 → ∀ (κ : String → Option Kind) (e : Spec.Expr) (k : Kind) (le : Expr),
    lowerC K sg κ e = some (k, le) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → s.steps ≤ g.steps → ∀ (d : Nat),
    ∀ N ≥ K * d, ERes3 1 k (isLitE e) s g ((Spec.eval ds d e).run.run s) ((evalExpr cx N env le).run.run g) :=
  Gala.M5.calls_correct_one

open Gala Gala.M5 GoCore.Full in
theorem body_strict_one : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → sg.S = 1 → ∀ (F : Spec.Func) (xks : List (String × Kind)) (ρ : Kind) (lb : List Stmt),
    sigOf sg.st sg.se F = some (xks, ρ) → lowerBody K sg F = some lb → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg (paramKinds xks) s.toCore g env → s.steps ≤ g.steps → ∀ (d : Nat) {v : Spec.Val} {s' : Spec.St},
    ((Spec.eval ds d F.body).run.run s = (.ok v, s') ∨ (Spec.eval ds d F.body).run.run s = (.error (.ret v), s')) →
    ∀ N ≥ K * d + 3, ∃ w g', (execStmts cx N env lb).run.run g = (.error (.ret [w]), g') ∧ KV ρ v w ∧
      g.steps + s'.steps + 1 ≤ g'.steps + s.steps :=
  Gala.M5.body_strict_one

open Gala Gala.M5 GoCore.Full in
theorem progSigs_S : ∀ (ds : Spec.Decls), (progSigs ds).S = progS ds :=
  Gala.M5.progSigs_S

open Gala Gala.M5 GoCore.Full in
theorem progS_one : ∀ {ds : Spec.Decls}, progSealeds ds = [] → progS ds = 1 :=
  Gala.M5.progS_one

open Gala Gala.M5 GoCore.Full in
theorem seg_table : structTable segDs "Seg" = some segFields :=
  Gala.M5.seg_table

open Gala Gala.M5 GoCore.Full in
theorem mkSeg_lowerFun : lowerFun 17 (progSigs segDs) "mkSeg" mkSegF = some mkSegBody :=
  Gala.M5.mkSeg_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem segAX_lowerFun : lowerFun 11 (progSigs segDs) "segAX" segAXF = some segAXBody :=
  Gala.M5.segAX_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem segBY_not_lowered : lowerFun 11 (progSigs segDs) "segBY" segBYF = none :=
  Gala.M5.segBY_not_lowered

open Gala Gala.M5 GoCore.Full in
theorem lowerC_monoS : ∀ {K : Nat} {sg sg' : Sigs}, SigsLe sg sg' → ∀ (κ : String → Option Kind) (e : Spec.Expr)
    (r : Kind × Expr), lowerC K sg κ e = some r → lowerC K sg' κ e = some r :=
  Gala.M5.lowerC_monoS

open Gala Gala.M5 GoCore.Full in
theorem lowerFun_monoS : ∀ {K : Nat} {sg sg' : Sigs}, SigsLe sg sg' → ∀ (f : String) (F : Spec.Func)
    (lb : List Stmt), lowerFun K sg f F = some lb → lowerFun K sg' f F = some lb :=
  Gala.M5.lowerFun_monoS

open Gala Gala.M5 GoCore.Full in
theorem applyCall_go : ∀ {cx : Ctx} {p pm : PkgCtx}, StdOK cx p → ∀ {T C : String} {cs : Cases} {tag : Nat}
    {fl : List (String × BKind)}, CaseOK cx pm T C cs tag fl → ∀ {fi : Nat}, SealedOK cx pm fi T cs →
    ((sealedTys cs).map (·.1)).Nodup → ∀ (n : Nat) (ws : List Val) (vs : List Spec.Val),
    KRel (fl.map (·.2.kind)) vs ws → ∀ (g : St) (j : Nat), g.steps = j + 1 + fl.length → ∀ (cell : Nat),
    g.cells[cell]? = some (.struct_ (.named "main" C []) []) →
    ∃ g', (callValue cx (n + 22) (applyFn fl T C cell) ws false).run.run g =
      (.ok [.struct_ (.named "main" T []) (sealedWs cs fl vs tag)], g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.applyCall_go

open Gala Gala.M5 GoCore.Full in
theorem getField_sealed : ∀ (ds : Spec.Decls) {T : String} {cs : Cases}, sealedTable ds T = some cs →
    ∀ {c : String} {tag : Nat} {fl : List (String × BKind)}, cs.lookup c = some (tag, fl) →
    ∀ {vs : List Spec.Val}, BVals fl vs → ∀ {F : String} {b : BKind}, (slotsOf cs).lookup F = some b →
    ∀ (core : Spec.Core), ∃ u w, (Spec.getField ds (.sealed T c vs) F).run.run core = (.ok u, core) ∧
      slotGo fl vs F b = .struct_ (immTy (kindTy b.kind)) [w] ∧ KV b.kind u w ∧ Typed w :=
  Gala.M5.getField_sealed

open Gala Gala.M5 GoCore.Full in
theorem shape_table : sealedTable shapeDs "Shape" = some shapeCases :=
  Gala.M5.shape_table

open Gala Gala.M5 GoCore.Full in
theorem shape_S : (progSigs shapeDs).S = 2 :=
  Gala.M5.shape_S

open Gala Gala.M5 GoCore.Full in
theorem mkCircle_lowerFun : lowerFun 24 (progSigs shapeDs) "mkCircle" mkCircleF = some mkCircleBody :=
  Gala.M5.mkCircle_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem circW_lowerFun : lowerFun 24 (progSigs shapeDs) "circW" circWF = some circWBody :=
  Gala.M5.circW_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem shape_decls : sealedDecls ("Shape", shapeCases) =
    [.type [.mk "Shape" [] false (.structType [.mk ["R"] immIntE, .mk ["W"] immIntE, .mk ["H"] immIntE,
        .mk ["_variant"] (.ident "uint8")])],
     .value true [.mk ["_Shape_Circle"] (some (.ident "uint8")) [.intLit 1],
       .mk ["_Shape_Rect"] (some (.ident "uint8")) [.intLit 2],
       .mk ["_Shape_Empty"] (some (.ident "uint8")) [.intLit 3]],
     .type [.mk "Circle" [] false (.structType [])],
     shapeApply "Circle" [.mk ["R"] (.ident "int")]
       [.keyValue (.ident "R") (.call newImmSel [.ident "R"] false), .keyValue (.ident "_variant") (.ident "_Shape_Circle")],
     shapeUnapply "Circle" (.index (stdN "Option") [.ident "int"])
       [.if_ none (shapeIs "Circle")
          [.ret [.call (.selector (.composite (some (.index (stdN "Some") [.ident "int"])) []) "Apply") [shapeGet "R"] false]] none,
        .ret [.call (.selector (.composite (some (.index (stdN "None") [.ident "int"])) []) "Apply") [] false]],
     .type [.mk "Rect" [] false (.structType [])],
     shapeApply "Rect" [.mk ["W"] (.ident "int"), .mk ["H"] (.ident "int")]
       [.keyValue (.ident "W") (.call newImmSel [.ident "W"] false), .keyValue (.ident "H") (.call newImmSel [.ident "H"] false),
        .keyValue (.ident "_variant") (.ident "_Shape_Rect")],
     shapeUnapply "Rect" (.index (stdN "Option") [tupIntE])
       [.if_ none (shapeIs "Rect")
          [.ret [.call (.selector (.composite (some (.index (stdN "Some") [tupIntE])) []) "Apply")
            [.composite (some tupIntE) [.keyValue (.ident "V1") (.call newImmSel [shapeGet "W"] false),
              .keyValue (.ident "V2") (.call newImmSel [shapeGet "H"] false)]] false]] none,
        .ret [.call (.selector (.composite (some (.index (stdN "None") [tupIntE])) []) "Apply") [] false]],
     .type [.mk "Empty" [] false (.structType [])],
     shapeApply "Empty" [] [.keyValue (.ident "_variant") (.ident "_Shape_Empty")],
     shapeUnapply "Empty" (.ident "bool") [.ret [shapeIs "Empty"]]] :=
  Gala.M5.shape_decls

open Gala Gala.M5 GoCore.Full in
theorem circW_zero : ∀ (c : Spec.Core),
    (Spec.getField shapeDs (.sealed "Shape" "Circle" [.int 5]) "W").run.run c = (.ok (.int 0), c) ∧
      sealedWs shapeCases [("R", .int)] [.int 5] 1 =
        [.struct_ (immTy intTy) [.int intTy 5], .struct_ (immTy intTy) [.int intTy 0],
         .struct_ (immTy intTy) [.int intTy 0], .int (.int .uint8) 1] ∧
      KV .int (.int 0) (.int intTy 0) :=
  Gala.M5.circW_zero

open Gala Gala.M5 GoCore.Full in
theorem unapply_correct : ∀ {cx : Ctx} {p pm : PkgCtx}, StdOptOK cx p → ∀ {fi : Nat} {T : String} {cs : Cases},
    SealedOK cx pm fi T cs → ((sealedTys cs).map (·.1)).Nodup → ∀ {C : String} {tag : Nat}
    {fl : List (String × BKind)}, UnapplyOK cx pm T C cs tag fl →
    ∀ (n : Nat) (env : Env), env.pkg = "main" → env.lookup C = none → env.tenv = [] →
    ∀ (e : Expr) (sv : Spec.Val) (w : Val), KV (.sealed_ T cs) sv w → ∀ (g g1 : St),
    (evalExpr cx (n + 67) env e).run.run
      { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) } =
        (.ok w, g1) →
    GFrame { g with cells := g.cells.push (.struct_ (.named "main" C []) []), types := g.types.push (.named "main" C []) } g1 →
    ∀ (j : Nat), g1.steps = j + unapplyU fl (caseMatch C sv).isSome →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee C) [e] false)).run.run g =
      (.ok (unapplyVal fl (caseMatch C sv)), g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.unapply_correct

open Gala Gala.M5 GoCore.Full in
theorem unapply_local : ∀ {cx : Ctx} {p pm : PkgCtx}, StdOptOK cx p → ∀ {fi : Nat} {T : String} {cs : Cases},
    SealedOK cx pm fi T cs → ((sealedTys cs).map (·.1)).Nodup → ∀ {C : String} {tag : Nat}
    {fl : List (String × BKind)}, UnapplyOK cx pm T C cs tag fl →
    ∀ (n : Nat) (env : Env), env.pkg = "main" → env.lookup C = none → env.tenv = [] →
    ∀ (x : String) (cell : Nat), env.lookup x = some cell → x ≠ "_" →
    ∀ (sv : Spec.Val) (w : Val), KV (.sealed_ T cs) sv w → ∀ (g : St), g.cells[cell]? = some w →
    ∀ (j : Nat), g.steps = j + unapplyU fl (caseMatch C sv).isSome →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee C) [.ident x] false)).run.run g =
      (.ok (unapplyVal fl (caseMatch C sv)), g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.unapply_local

open Gala Gala.M5 GoCore.Full in
theorem lowerProg_unapply : ∀ {K : Nat} {ds : Spec.Decls} {p : Program}, lowerProg K ds = some p →
    ∀ {T : String} {cs : Cases}, sealedTable ds T = some cs → ∀ {C : String} {tag : Nat}
    {fl : List (String × BKind)}, cs.lookup C = some (tag, fl) →
    ∃ pstd pm fi, StdOptOK (buildCtx p) pstd ∧ SealedOK (buildCtx p) pm fi T cs ∧
      ((sealedTys cs).map (·.1)).Nodup ∧ UnapplyOK (buildCtx p) pm T C cs tag fl :=
  Gala.M5.lowerProg_unapply

open Gala Gala.M5 GoCore.Full in
theorem shape_unapply_circle : ∀ {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat},
    ShapeCtx cx p pm fi env s cell → ∀ (n : Nat) (g : St), g.cells[cell]? = some circle5 → ∀ (j : Nat),
    g.steps = j + 4 →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Circle") [.ident s] false)).run.run g =
      (.ok (optV intTy (.int intTy 5) 1), g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.shape_unapply_circle

open Gala Gala.M5 GoCore.Full in
theorem shape_unapply_rect : ∀ {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat},
    ShapeCtx cx p pm fi env s cell → ∀ (n : Nat) (g : St), g.cells[cell]? = some rect23 → ∀ (j : Nat),
    g.steps = j + 7 →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Rect") [.ident s] false)).run.run g =
      (.ok (optV (stdTy "Tuple" [intTy, intTy])
        (.struct_ (stdTy "Tuple" [intTy, intTy]) [.struct_ (immTy intTy) [.int intTy 2], .struct_ (immTy intTy) [.int intTy 3]]) 1),
        g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.shape_unapply_rect

open Gala Gala.M5 GoCore.Full in
theorem shape_unapply_empty : ∀ {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat},
    ShapeCtx cx p pm fi env s cell → ∀ (n : Nat) (g : St), g.cells[cell]? = some emptyV → ∀ (j : Nat),
    g.steps = j + 1 →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Empty") [.ident s] false)).run.run g =
      (.ok (.bool .bool true), g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.shape_unapply_empty

open Gala Gala.M5 GoCore.Full in
theorem shape_unapply_mismatch : ∀ {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat},
    ShapeCtx cx p pm fi env s cell → ∀ (n : Nat) (g : St), g.cells[cell]? = some rect23 → ∀ (j : Nat),
    g.steps = j + 2 →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Circle") [.ident s] false)).run.run g =
      (.ok (optV intTy (.int intTy 0) 0), g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.shape_unapply_mismatch

open Gala Gala.M5 GoCore.Full in
theorem shape_unapply_empty_miss : ∀ {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat},
    ShapeCtx cx p pm fi env s cell → ∀ (n : Nat) (g : St), g.cells[cell]? = some circle5 → ∀ (j : Nat),
    g.steps = j + 1 →
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Empty") [.ident s] false)).run.run g =
      (.ok (.bool .bool false), g') ∧ GFrame g g' ∧ g'.steps = j :=
  Gala.M5.shape_unapply_empty_miss

open Gala Gala.M5 GoCore.Full in
theorem shapeCtx_of_lowerProg : ∀ {K : Nat} {q : Program}, lowerProg K shapeDs = some q → ∀ (cell : Nat),
    ∃ p pm fi, ShapeCtx (buildCtx q) p pm fi (shapeEnv cell) "s" cell :=
  Gala.M5.shapeCtx_of_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem mem_allMethods_progOf : ∀ {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool}, (∀ d ∈ fs, d.1 ≠ "init") →
    (ses.flatMap fun x => x.2.map (·.1)).Nodup → ∀ (k : String) (me : Method),
    me ∈ (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k [] ↔ me ∈ methsNamed sts ses k :=
  Gala.M5.mem_allMethods_progOf

open Gala Gala.M5 GoCore.Full in
theorem allMethods_progOf_reads : ∀ {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool}, (∀ d ∈ fs, d.1 ≠ "init") →
    (ses.flatMap fun x => x.2.map (·.1)).Nodup →
    (∀ k, (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).contains k = !(methsNamed sts ses k).isEmpty) ∧
    (∀ k, ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).isEmpty = (methsNamed sts ses k).isEmpty) ∧
    (∀ k f, ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).all f = (methsNamed sts ses k).all f) ∧
    Hoist.takesAddress (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))) =
      fun called m => (methsNamed sts ses m).any (·.ptr) || (called && (methsNamed sts ses m).isEmpty) :=
  Gala.M5.allMethods_progOf_reads

open Gala Gala.M5 GoCore.Full in
theorem structFields_progOf : ∀ {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool}, (∀ d ∈ fs, d.1 ≠ "init") → ∀ {x : String},
    x ∈ Hoist.structFields (buildCtx (progOf sts ses fs fmt)) →
    x ∈ ((mainDecls sts ses fs).flatMap dEntries).flatMap (fun e => objFields e.2) ∨ x ∈ stdFieldNames :=
  Gala.M5.structFields_progOf

open Gala Gala.M5 GoCore.Full in
theorem fitsAll_of : ∀ {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool}, (∀ d ∈ fs, d.1 ≠ "init") →
    (ses.flatMap fun x => x.2.map (·.1)).Nodup →
    (∀ (M : Std.HashMap String (List Method)) (F : Std.HashSet String),
      (∀ k, M.contains k = !(methsNamed sts ses k).isEmpty) →
      (∀ k, (M.getD k []).isEmpty = (methsNamed sts ses k).isEmpty) →
      (∀ k f, (M.getD k []).all f = (methsNamed sts ses k).all f) →
      Hoist.takesAddress M = (fun called m => (methsNamed sts ses m).any (·.ptr) || (called && (methsNamed sts ses m).isEmpty)) →
      (∀ x, x ∉ progFields ses fs sts → x ∉ F) →
      fitsAllIn M F sts ses fs fmt = true) →
    fitsAll sts ses fs fmt = true :=
  Gala.M5.fitsAll_of

open Gala Gala.M5 GoCore.Full in
theorem shape_lowerProg : lowerProg 24 shapeDs = some (progOf [] shapeSes shapeFs) :=
  Gala.M5.shape_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem shape_ctx : ∀ (cell : Nat),
    ∃ p pm fi, ShapeCtx (buildCtx (progOf [] shapeSes shapeFs)) p pm fi (shapeEnv cell) "s" cell :=
  Gala.M5.shape_ctx

open Gala Gala.M5 GoCore.Full in
theorem shape_funRel : FunRel 24 (progSigs shapeDs) shapeDs (buildCtx (progOf [] shapeSes shapeFs)) "main" :=
  Gala.M5.shape_funRel

open Gala Gala.M5 GoCore.Full in
theorem shape_gc : Order.gc (progOf [] shapeSes shapeFs) = progOf [] shapeSes shapeFs :=
  Gala.M5.shape_gc

open Gala Gala.M5 GoCore.Full in
theorem one_spec_ok : (Spec.eval oneDs 3 oneCall).run.run { incCore with steps := 10 } =
    (.ok (.int 1), { incCore with steps := 8 }) :=
  Gala.M5.one_spec_ok

open Gala Gala.M5 GoCore.Full in
theorem one_gocore_strict : ∀ (N : Nat), N ≥ 33 →
    ∃ w g', (evalExpr oneCtx N incEnv oneCallG).run.run incSt = (.ok w, g') ∧ VRel (.int 1) w ∧ 9 ≤ g'.steps :=
  Gala.M5.one_gocore_strict

open Gala Gala.M5 GoCore.Full in
theorem ordProg_gc :
    declAt (Order.gc ordProg) 0 0 0 = some (.func "fact" none [] factSig (some factBody)) ∧
    declAt (Order.gc ordProg) 0 0 1 = some (.func "g" none [] gSig (some gBody)) :=
  Gala.M5.ordProg_gc

open Gala Gala.M5 GoCore.Full in
theorem body3_div_call :
    ¬ Body3 [.ret [.binary "+" (.binary "/" (.ident "x") (.ident "z")) (.call (.ident "f") [.ident "x"] false)]] :=
  Gala.M5.body3_div_call

open Gala Gala.M5 GoCore.Full in
theorem body3_div_arg_call :
    ¬ Body3 [.ret [.call (.ident "g") [.binary "/" (.ident "x") (.ident "z"), .call (.ident "f") [] false] false]] :=
  Gala.M5.body3_div_arg_call

open Gala Gala.M5 GoCore.Full in
theorem body3_div_inside_call :
    Body3 [.ret [.binary "+" (.call (.ident "f") [.binary "/" (.ident "x") (.ident "z")] false)
      (.call (.ident "g") [] false)]] :=
  Gala.M5.body3_div_inside_call

open Gala Gala.M5 GoCore.Full in
theorem tailIf_lowerBody : lowerBody 11 shapeSg tailIfF = some tailIfG :=
  Gala.M5.tailIf_lowerBody

open Gala Gala.M5 GoCore.Full in
theorem armNest_lowerBody : lowerBody 11 shapeSg armNestF = some armNestG :=
  Gala.M5.armNest_lowerBody

open Gala Gala.M5 GoCore.Full in
theorem retInArm_not_lowered :
    lowerC 11 shapeSg (fun _ => none) (.ifExpr (.lit (.bool true)) (.block [.ret (some (iL 1)), iL 2]) (iL 3)) = none :=
  Gala.M5.retInArm_not_lowered

open Gala Gala.M5 GoCore.Full in
theorem iife_correct_instance : ∀ (steps d : Nat), steps ≤ 10 →
    ∀ N ≥ 11 * d, ERes3 1 .int false { incCore with steps } incSt
      ((Spec.eval incDs d ifCall).run.run { incCore with steps })
      ((evalExpr incCtx N incEnv ifCallG).run.run incSt) :=
  Gala.M5.iife_correct_instance

open Gala Gala.M5 GoCore.Full in
theorem if_spec_ok : (Spec.eval incDs 3 ifCall).run.run { incCore with steps := 10 } =
    (.ok (.int 4), { incCore with steps := 5 }) :=
  Gala.M5.if_spec_ok

open Gala Gala.M5 GoCore.Full in
theorem iife_gocore_ok : ∀ (N : Nat), N ≥ 33 →
    ∃ w g', (evalExpr incCtx N incEnv ifCallG).run.run incSt = (.ok w, g') ∧ VRel (.int 4) w ∧ ¬ UInt w :=
  Gala.M5.iife_gocore_ok

open Gala Gala.M5 GoCore.Full in
theorem iifeProg_gc : declAt (Order.gc iifeProg) 0 0 1 = some (.func "pick" none [] pickSig (some pickG)) :=
  Gala.M5.iifeProg_gc

open Gala Gala.M5 GoCore.Full in
theorem body3_div_iife :
    ¬ Body3 [.ret [.binary "+" (.binary "/" (.ident "x") (.ident "z"))
      (iife .int (ifT (.ident "b") [.ret [.intLit 1]] [.ret [.intLit 2]]))]] :=
  Gala.M5.body3_div_iife

open Gala Gala.M5 GoCore.Full in
theorem body3_iife_div_inside :
    Body3 [.ret [.binary "+" (.ident "x")
      (iife .int (ifT (.ident "b") [.ret [.binary "/" (.ident "x") (.ident "z")]] [.ret [.intLit 2]]))]] :=
  Gala.M5.body3_iife_div_inside

open Gala Gala.M5 GoCore.Full in
theorem nestedBlock_not_lowered :
    lowerC 11 shapeSg (fun _ => none) (.ifExpr (.lit (.bool true))
      (.block [.decl .val ["t"] false none [iL 1], .block [.decl .val ["t"] false none [iL 2], .name "t"]])
      (iL 3)) = none :=
  Gala.M5.nestedBlock_not_lowered

open Gala Gala.M5 GoCore.Full in
theorem paramShadow_not_lowered : lowerBody 11 shapeSg shadowF = none :=
  Gala.M5.paramShadow_not_lowered

open Gala Gala.M5 GoCore.Full in
theorem scopeOK_redecl_in_arm :
    scopeOK [] [ifT (.ident "b") [.decl (.value false [.mk ["t"] none [.intLit 1]]),
      .decl (.value false [.mk ["t"] none [.intLit 2]]), .ret [.ident "t"]] [.ret [.intLit 0]]] = false :=
  Gala.M5.scopeOK_redecl_in_arm

open Gala Gala.M5 GoCore.Full in
theorem scopeOK_sibling_arms :
    scopeOK ["t"] [ifT (.ident "b") [.decl (.value false [.mk ["t"] none [.intLit 1]]), .ret [.ident "t"]]
      [.decl (.value false [.mk ["t"] none [.intLit 2]]), .ret [.ident "t"]]] = true :=
  Gala.M5.scopeOK_sibling_arms

open Gala Gala.M5 GoCore.Full in
theorem sw_lowerFun : lowerFun 11 swSg "sw" swF = some swGo :=
  Gala.M5.sw_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem tmpParam_not_lowered : lowerFun 11 swSg "sw" tmpParamF = none :=
  Gala.M5.tmpParam_not_lowered

open Gala Gala.M5 GoCore.Full in
theorem tmpParam_loop_lowers :
    (lowerLoop 11 swSg "sw" [("_tmp_1", .int), ("b", .int), ("n", .int)] .int
      (paramKinds [("_tmp_1", .int), ("b", .int), ("n", .int)]) tmpParamF.body).isSome = true :=
  Gala.M5.tmpParam_loop_lowers

open Gala Gala.M5 GoCore.Full in
theorem tmpCall_lowered : (lowerFun 11 tmpCallSg "sw" { swF with body := tmpCallBody }).isSome = true :=
  Gala.M5.tmpCall_lowered

open Gala Gala.M5 GoCore.Full in
theorem tmpCall_no_funRel : ∀ (K : Nat) (ds : Spec.Decls) (cx : Ctx) (P : String), ¬ FunRel K tmpCallSg ds cx P :=
  Gala.M5.tmpCall_no_funRel

open Gala Gala.M5 GoCore.Full in
theorem loop_calls_instance : ∀ (steps d : Nat), steps ≤ 40 →
    ∀ N ≥ 11 * d, ERes3 1 .int (isLitE swCall) { incCore with steps } { incSt with steps := 40 }
      ((Spec.eval swDs d swCall).run.run { incCore with steps })
      ((evalExpr swCtx N incEnv swCallG).run.run { incSt with steps := 40 }) :=
  Gala.M5.loop_calls_instance

open Gala Gala.M5 GoCore.Full in
theorem sw_spec_ok : (Spec.eval swDs 8 swCall).run.run { incCore with steps := 40 } =
    (.ok (.int (-1)), { incCore with steps := 9 }) :=
  Gala.M5.sw_spec_ok

open Gala Gala.M5 GoCore.Full in
theorem sw_gocore_ok : ∀ (N : Nat), N ≥ 88 →
    ∃ w g', (evalExpr swCtx N incEnv swCallG).run.run { incSt with steps := 40 } = (.ok w, g') ∧ VRel (.int (-1)) w :=
  Gala.M5.sw_gocore_ok

open Gala Gala.M5 GoCore.Full in
theorem simAll : ∀ (c : Ctx) (k n n' : Nat), n ≤ n' → SimAll c k n n' :=
  Gala.M5.simAll

open Gala Gala.M5 GoCore.Full in
theorem syncAll : ∀ (c : Ctx) (n : Nat), SyncAll c n :=
  Gala.M5.syncAll

open Gala Gala.M5 GoCore.Full in
theorem runProgramAt_sync : ∀ (ord : Order) (prog : Program) (d f : Nat),
    Sync ((runGo (buildCtx (ord prog)) d).run.run (initSt f)).2 :=
  Gala.M5.runProgramAt_sync

open Gala Gala.M5 GoCore.Full in
theorem runProgramAt_adequate : ∀ (ord : Order) (prog : Program) {d d' f f' : Nat},
    d ≤ d' → f ≤ f' → (runProgramAt ord prog d f).1 ≠ .fuel →
    runProgramAt ord prog d' f' = runProgramAt ord prog d f :=
  Gala.M5.runProgramAt_adequate

open Gala Gala.M5 GoCore.Full in
theorem runProgram_adequate : ∀ (prog : Program) {f f' : Nat}, f ≤ f' →
    (runProgram prog f).1 ≠ .fuel → runProgram prog f' = runProgram prog f :=
  Gala.M5.runProgram_adequate

open Gala Gala.M5 GoCore.Full in
theorem sw_gocore_more : ∀ (N N' j : Nat), N ≥ 88 → N ≤ N' →
    ∃ w g', (evalExpr swCtx N' incEnv swCallG).run.run { incSt with steps := 40 + j } =
      (.ok w, shift j g') ∧ VRel (.int (-1)) w :=
  Gala.M5.sw_gocore_more

open Gala Gala.M5 GoCore.Full in
theorem sw_gocore_sync : ∀ (N : Nat),
    Sync ((evalExpr swCtx N incEnv swCallG).run.run { incSt with steps := 40 }).2 :=
  Gala.M5.sw_gocore_sync

open Gala Gala.M5 GoCore.Full in
theorem fitsSs_sound : ∀ (s : Hoist.Scope) (ss : List Stmt), fitsSs s ss = true → FitsSs s ss :=
  Gala.M5.fitsSs_sound

open Gala Gala.M5 GoCore.Full in
theorem lowerProg_funRel : ∀ {K : Nat} {ds : Spec.Decls} {p : Program}, lowerProg K ds = some p →
    FunRel K (progSigs ds (progFmt p)) ds (buildCtx p) "main" :=
  Gala.M5.lowerProg_funRel

open Gala Gala.M5 GoCore.Full in
theorem lowerProg_gc : ∀ {K : Nat} {ds : Spec.Decls} {p : Program}, lowerProg K ds = some p →
    Order.gc p = p :=
  Gala.M5.lowerProg_gc

open Gala Gala.M5 GoCore.Full in
theorem sw_lowerProg : lowerProg 11 swDs = some (progOf [] [] swFs) :=
  Gala.M5.sw_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem inc_lowerProg : lowerProg 11 incDs = some (progOf [] [] incFs) :=
  Gala.M5.inc_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem sw_buildCtx : buildCtx (progOf [] [] swFs) = swCtx :=
  Gala.M5.sw_buildCtx

open Gala Gala.M5 GoCore.Full in
theorem inc_buildCtx : buildCtx (progOf [] [] incFs) = incCtx :=
  Gala.M5.inc_buildCtx

open Gala Gala.M5 GoCore.Full in
theorem evenOdd_lowerProg : lowerProg 11 evenOddDs = some (progOf [] [] evenOddFs) :=
  Gala.M5.evenOdd_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem evenOdd_funRel : FunRel 11 evenOddSg evenOddDs (buildCtx (progOf [] [] evenOddFs)) "main" :=
  Gala.M5.evenOdd_funRel

open Gala Gala.M5 GoCore.Full in
theorem evenOdd_gc : Order.gc (progOf [] [] evenOddFs) = progOf [] [] evenOddFs :=
  Gala.M5.evenOdd_gc

open Gala Gala.M5 GoCore.Full in
theorem dup_not_lowered :
    lowerProg 11 { evenOddDs with funcs := [("isEven", isEvenF), ("isEven", isOddF)] } = none :=
  Gala.M5.dup_not_lowered

open Gala Gala.M5 GoCore.Full in
theorem int_not_lowered : lowerProg 11 { evenOddDs with funcs := [("int", isEvenF)] } = none :=
  Gala.M5.int_not_lowered

-- M5 step 4a: a program with structs, through `lowerProg` (Gala/M5/StructInst.lean).

open Gala Gala.M5 GoCore.Full in
theorem mk_lowerFun : lowerFun 11 (progSigs ptDs) "mk" mkF = some mkBody :=
  Gala.M5.mk_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem px_lowerFun : lowerFun 11 (progSigs ptDs) "px" pxF = some pxBody :=
  Gala.M5.px_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem tw_lowerProg : lowerProg 11 twDs = some (progOf twSts [] twFs) :=
  Gala.M5.tw_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem tw_funRel : FunRel 11 (progSigs twDs) twDs (buildCtx (progOf twSts [] twFs)) "main" :=
  Gala.M5.tw_funRel

open Gala Gala.M5 GoCore.Full in
theorem tw_gc : Order.gc (progOf twSts [] twFs) = progOf twSts [] twFs :=
  Gala.M5.tw_gc

open Gala Gala.M5 GoCore.Full in
theorem pt_lowerProg : lowerProg 11 ptDs = some (progOf ptSts [] ptFs) :=
  Gala.M5.pt_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem pt_funRel : FunRel 11 (progSigs ptDs) ptDs (buildCtx (progOf ptSts [] ptFs)) "main" :=
  Gala.M5.pt_funRel

open Gala Gala.M5 GoCore.Full in
theorem pt_gc : Order.gc (progOf ptSts [] ptFs) = progOf ptSts [] ptFs :=
  Gala.M5.pt_gc

open Gala Gala.M5 GoCore.Full in
theorem changeable_not_fits : fitsSs chScope [.ret [.binary "+" (.ident "x") (.intLit 1)]] = false :=
  Gala.M5.changeable_not_fits

open Gala Gala.M5 GoCore.Full in
theorem swProg_gc : declAt (Order.gc swProg) 0 0 0 = some (.func "sw" none [] swSig (some swGo)) :=
  Gala.M5.swProg_gc

open Gala Gala.M5 GoCore.Full in
theorem kszOf_ok : ∀ (ds : Spec.Decls), KszOK ds (kszOf ds) :=
  Gala.M5.kszOf_ok

open Gala Gala.M5 GoCore.Full in
theorem calls_stutter : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat),
    FunRel K sg ds cx P → 11 ≤ K → KszOK ds Q → ∀ (κ : String → Option Kind) (e : Spec.Expr) (k : Kind)
    (le : Expr), lowerC K sg κ e = some (k, le) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ (d : Nat),
    ∀ N ≥ K * d, Stut Q (esz e) s g ((Spec.eval ds d e).run.run s) ((evalExpr cx N env le).run.run g) :=
  Gala.M5.calls_stutter

open Gala Gala.M5 GoCore.Full in
theorem calls_fuel : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat),
    FunRel K sg ds cx P → 11 ≤ K → KszOK ds Q → ∀ (κ : String → Option Kind) (e : Spec.Expr) (k : Kind)
    (le : Expr), lowerC K sg κ e = some (k, le) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → ∀ (d : Nat), s.steps ≤ d → Q * (g.steps + 1) + esz e ≤ s.steps →
    ((Spec.eval ds d e).run.run s).1 = .error .fuel →
    ∀ N ≥ K * d, ((evalExpr cx N env le).run.run g).1 = .error .fuel :=
  Gala.M5.calls_fuel

open Gala Gala.M5 GoCore.Full in
theorem calls_diverge : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → ∀ (κ : String → Option Kind) (e : Spec.Expr) (k : Kind) (le : Expr),
    lowerC K sg κ e = some (k, le) → ∀ (c : Spec.Core) (g : St) (env : Env), Inv3 cx P sg κ c g env →
    (∀ n, ((Spec.eval ds n e).run.run { toCore := c, steps := n }).1 = .error .fuel) →
    ∀ N m, ((evalExpr cx N env le).run.run { g with steps := m }).1 = .error .fuel :=
  Gala.M5.calls_diverge

open Gala Gala.M5 GoCore.Full in
theorem sw_kszOf : kszOf swDs = 15 :=
  Gala.M5.sw_kszOf

open Gala Gala.M5 GoCore.Full in
theorem spin_kszOf : kszOf spinDs = 7 :=
  Gala.M5.spin_kszOf

open Gala Gala.M5 GoCore.Full in
theorem sw_gocore_steps : ∀ (N : Nat), N ≥ 88 →
    ∃ w g', (evalExpr swCtx N incEnv swCallG).run.run { incSt with steps := 40 } = (.ok w, g') ∧
      VRel (.int (-1)) w ∧ g'.steps ≤ 38 :=
  Gala.M5.sw_gocore_steps

open Gala Gala.M5 GoCore.Full in
theorem sw_spec_fuel : ((Spec.eval swDs 20 swCall).run.run { incCore with steps := 20 }).1 = .error .fuel :=
  Gala.M5.sw_spec_fuel

open Gala Gala.M5 GoCore.Full in
theorem sw_gocore_fuel : ∀ N ≥ 11 * 20,
    ((evalExpr swCtx N incEnv swCallG).run.run { incSt with steps := 0 }).1 = .error .fuel :=
  Gala.M5.sw_gocore_fuel

open Gala Gala.M5 GoCore.Full in
theorem spin_lowerFun : lowerFun 11 spinSg "spin" spinF = some spinGo :=
  Gala.M5.spin_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem spin_lowerProg : lowerProg 11 spinDs = some (progOf [] [] spinFs) :=
  Gala.M5.spin_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem spin_funRel : FunRel 11 spinSg spinDs spinCtx "main" :=
  Gala.M5.spin_funRel

open Gala Gala.M5 GoCore.Full in
theorem spin_spec_diverges : ∀ n,
    ((Spec.eval spinDs n spinCall).run.run { incCore with steps := n }).1 = .error .fuel :=
  Gala.M5.spin_spec_diverges

open Gala Gala.M5 GoCore.Full in
theorem spin_gocore_diverges : ∀ N m,
    ((evalExpr spinCtx N incEnv spinCallG).run.run { incSt with steps := m }).1 = .error .fuel :=
  Gala.M5.spin_gocore_diverges

open Gala Gala.M5 GoCore.Full in
theorem pats_correct : ∀ {ds : Spec.Decls} {cx : Ctx} {p pm : PkgCtx}, StdOptOK cx p → ∀ {fi : Nat} {T : String}
    {cs : Cases} {vs : List Spec.Variant}, ds.sealeds.lookup T = some vs → casesOf 1 vs = some cs →
    SealedOK cx pm fi T cs → ((sealedTys cs).map (·.1)).Nodup → ∀ {pat : Spec.Pat} {C : String}
    {fl : List (String × BKind)} {bs : List (Option String)}, armPat cs pat = some (.ext C fl bs) →
    ∀ {tag : Nat}, UnapplyOK cx pm T C cs tag fl →
    (bs.filterMap id).Nodup → ∀ {P : String} {sg : Sigs} {κ : String → Option Kind}
    (i M : Nat) (env : Env) (c : Spec.Core) (g : St) (rest : List Stmt),
    Inv3 cx P sg κ c g env → env.pkg = "main" → env.lookup C = none →
    env.scopes.headD [] = [] → (∀ y ∈ armTmps i fl bs, κ y = none) →
    ∀ (scell : Nat), env.lookup subjName = some scell → ∀ {C' : String} {tag' : Nat}
    {fl' : List (String × BKind)} {fs : List Spec.Val}, cs.lookup C' = some (tag', fl') → BVals fl' fs →
    ∀ (w : Val), KV (.sealed_ T cs) (.sealed T C' fs) w → g.cells[scell]? = some w →
    ∀ (L G : Spec.Env) (j : Nat), g.steps = j + armCost fl bs (caseMatch C (.sealed T C' fs)).isSome →
    (Spec.matchPat ds L G pat (.sealed T C' fs)).run.run c =
        (.ok ((caseMatch C (.sealed T C' fs)).map (bindsOf bs)), c) ∧
      ∃ env' g', (execStmts cx (M + 74) env (armPre i C fl bs ++ rest)).run.run g =
          (execStmts cx (M + 74) env' rest).run.run g' ∧ g'.steps = j ∧
        (∃ cl, env'.lookup (tmpName (if fl.isEmpty then i else i + 1)) = some cl ∧
          g'.cells[cl]? = some (.bool .bool (caseMatch C (.sealed T C' fs)).isSome)) ∧
        (∀ fs', caseMatch C (.sealed T C' fs) = some fs' → ∀ x m, bs[m]? = some (some x) → ∃ cl,
          env'.lookup (binderTmp x) = some cl ∧ g'.cells[cl]? = some (baseGo (fs'.getD m .unit))) :=
  Gala.M5.pats_correct

open Gala Gala.M5 GoCore.Full in
theorem armCost_le : ∀ {fl : List (String × BKind)} {bs : List (Option String)}, (fl = [] ∨ PayloadOK fl) →
    bs.length = fl.length → ∀ (hit : Bool), armCost fl bs hit ≤ 12 :=
  Gala.M5.armCost_le

open Gala Gala.M5 GoCore.Full in
theorem area_S : (progSigs areaDs).S = 37 :=
  Gala.M5.area_S

open Gala Gala.M5 GoCore.Full in
theorem area_lowerFun : lowerFun 200 (progSigs areaDs) "area" areaF = some areaBody :=
  Gala.M5.area_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem pick996_lowerC : lowerC 200 (progSigs pick996Ds) (fun _ => none) pick996Call = some (.int, pick996CallG) :=
  Gala.M5.pick996_lowerC

open Gala Gala.M5 GoCore.Full in
theorem pick_spec_10 : ∃ s', (Spec.eval pick996Ds 9 pick996Call).run.run { pick996Core with steps := 30 } =
    (.ok (.int 10), s') :=
  Gala.M5.pick_spec_10

open Gala Gala.M5 GoCore.Full in
theorem pick_gocore_10 : ∀ (g : St), g.cells = #[] → g.types = #[] → g.out = "" → (progSigs pick996Ds).S * 30 ≤ g.steps →
    ∀ (N : Nat), N ≥ 200 * 9 →
    ∃ g', (evalExpr (buildCtx (progOf [] shapeSes pickFs)) N pick996Env pick996CallG).run.run g = (.ok (.int intTy 10), g') :=
  Gala.M5.pick_gocore_10

open Gala Gala.M5 GoCore.Full in
theorem area_lowerProg : lowerProg 200 areaDs = some (progOf [] shapeSes areaFs) :=
  Gala.M5.area_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem pick_lowerFun : lowerFun 200 (progSigs pick996Ds) "pick" pick996F = some pickBody :=
  Gala.M5.pick_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem pick_lowerProg : lowerProg 200 pick996Ds = some (progOf [] shapeSes pickFs) :=
  Gala.M5.pick_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem guardArm_sim : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (d : Nat),
    FunRel K sg ds cx P → ExprSim ds cx P K sg d → TailSim ds cx P K sg d →
    ∀ (r : Option Kind) (κ : String → Option Kind) (T : String) (cs : Cases), sg.se T = some cs →
    ∀ (s0 : Spec.St) (g0 : St), sg.S * s0.steps ≤ g0.steps →
    ∀ (sv : Spec.Val) (w : Val), KV (.sealed_ T cs) sv w →
    ∀ (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (i : Nat) (k : Kind),
    (∀ (i : Nat) (k : Kind) (ch : List Stmt), lowerArms K sg r κ T cs i rest = some (k, ch) → Covers cs sv rest →
      ∀ (t : Spec.St) (g : St) (env : Env) (scell : Nat), Inv3 cx P sg κ t.toCore g env →
        env.scopes.headD [] = [] → env.lookup subjName = some scell → g.cells[scell]? = some w →
        t.locals = s0.locals → SFrame s0.toCore t.toCore → GFrame g0 g →
        g0.steps + sg.S * t.steps + 12 * rest.length + 1 ≤ g.steps + sg.S * s0.steps →
        ∀ N, K * d + 4 * rest.length + 80 ≤ N →
        ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv rest).run.run t) ((execStmts cx N env ch).run.run g)) →
    ∀ (p : Spec.Pat) (ge b : Spec.Expr) (C : String) (fl : List (String × BKind)) (bs : List (Option String))
      (lg : Expr) (tl X : List Stmt),
    armPat cs p = some (.ext C fl bs) → (ArmPat.ext C fl bs).namesOK κ i = true →
    tailOf K sg r (bindKinds κ ((ArmPat.ext C fl bs).binds T cs)) b = some (k, tl) →
    lowerC K sg (bindKinds κ ((ArmPat.ext C fl bs).binds T cs)) ge = some (.bool, lg) →
    guardOK κ i fl bs lg tl = true →
    ((rest = [] ∧ X = [panicS (panicMsg T cs)]) ∨
      ∃ chR, lowerArms K sg r κ T cs (guardNext i fl bs) rest = some (k, chR) ∧ X = chR) →
    Covers cs sv ((p, some ge, b) :: rest) →
    ∀ (t : Spec.St) (g : St) (env : Env) (scell : Nat), Inv3 cx P sg κ t.toCore g env →
    env.scopes.headD [] = [] → env.lookup subjName = some scell → g.cells[scell]? = some w →
    t.locals = s0.locals → SFrame s0.toCore t.toCore → GFrame g0 g →
    g0.steps + sg.S * t.steps + 12 * (rest.length + 1) + 1 ≤ g.steps + sg.S * s0.steps →
    ∀ (N : Nat), K * d + 4 * (rest.length + 1) + 80 ≤ N →
    ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv ((p, some ge, b) :: rest)).run.run t)
      ((execStmts cx N env (guardArm i C fl bs lg tl X)).run.run g) :=
  Gala.M5.guardArm_sim

open Gala Gala.M5 GoCore.Full in
theorem w996_S : (progSigs w996Ds).S = 25 :=
  Gala.M5.w996_S

open Gala Gala.M5 GoCore.Full in
theorem w996_lowerFun : lowerFun 200 (progSigs w996Ds) "area" w996F = some w996Body :=
  Gala.M5.w996_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem w996_lowerC : lowerC 200 (progSigs w996Ds) (fun _ => none) w996Call = some (.int, w996CallG) :=
  Gala.M5.w996_lowerC

open Gala Gala.M5 GoCore.Full in
theorem w996_spec_10 : ∃ s', (Spec.eval w996Ds 9 w996Call).run.run { pick996Core with steps := 32 } =
    (.ok (.int 10), s') :=
  Gala.M5.w996_spec_10

open Gala Gala.M5 GoCore.Full in
theorem w996_gocore_10 : ∀ (g : St), g.cells = #[] → g.types = #[] → g.out = "" → (progSigs w996Ds).S * 32 ≤ g.steps →
    ∀ (N : Nat), N ≥ 200 * 9 →
    ∃ g', (evalExpr (buildCtx (progOf [] [("Shape", circCases)] w996Fs)) N pick996Env w996CallG).run.run g = (.ok (.int intTy 10), g') :=
  Gala.M5.w996_gocore_10

open Gala Gala.M5 GoCore.Full in
theorem gz_lowerFun : lowerFun 200 (progSigs gzDs) "gz" gzF = some gzBody :=
  Gala.M5.gz_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem gz_spec_2 : ∃ s', (Spec.eval gzDs 9 gzCall).run.run { pick996Core with steps := 30 } =
    (.ok (.int 2), s') :=
  Gala.M5.gz_spec_2

open Gala Gala.M5 GoCore.Full in
theorem gz_gocore_2 : ∀ (g : St), g.cells = #[] → g.types = #[] → g.out = "" → (progSigs gzDs).S * 30 ≤ g.steps →
    ∀ (N : Nat), N ≥ 200 * 9 →
    ∃ g', (evalExpr (buildCtx (progOf [] shapeSes gzFs)) N pick996Env gzCallG).run.run g = (.ok (.int intTy 2), g') :=
  Gala.M5.gz_gocore_2

open Gala Gala.M5 GoCore.Full in
theorem w996_lowerProg : lowerProg 200 w996Ds = some (progOf [] [("Shape", circCases)] w996Fs) :=
  Gala.M5.w996_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem gz_lowerProg : lowerProg 200 gzDs = some (progOf [] shapeSes gzFs) :=
  Gala.M5.gz_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem litTest_go : ∀ (cx : Ctx) (n : Nat) (env : Env) (g : St) {kb : Kind} {l : Spec.Lit}, litOK kb l = true →
    Predeclared cx env → kb.base = true → ∀ {sv : Spec.Val} {w : Val}, KV kb sv w → ¬ UInt w →
    ∀ {scell : Nat}, env.lookup subjName = some scell → g.cells[scell]? = some w →
    ∃ t, (evalExpr cx (n + 4) env (litTest l)).run.run g = (.ok (.bool t (Spec.valEq sv (litVal l))), g) :=
  Gala.M5.litTest_go

open Gala Gala.M5 GoCore.Full in
theorem lits_sim : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (d : Nat),
    ExprSim ds cx P K sg d → TailSim ds cx P K sg d →
    ∀ (r : Option Kind) (κ : String → Option Kind) (kb : Kind) (cov : Bool), kb.base = true →
    ∀ (s0 : Spec.St) (g0 : St), sg.S * s0.steps ≤ g0.steps →
    ∀ (sv : Spec.Val) (w : Val), KV kb sv w → ¬ UInt w →
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (k : Kind) (ch : LitChain),
    lowerLits K sg r κ kb cov arms = some (k, ch) → LCov sv arms →
    ∀ (t : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ t.toCore g env →
      (∀ y, binderOK y = true → (env.scopes.headD []).lookup y = none) →
      (litUses arms = true → SubjAt env g w) →
      t.locals = s0.locals → SFrame s0.toCore t.toCore → GFrame g0 g →
      g0.steps + sg.S * t.steps ≤ g.steps + sg.S * s0.steps →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv arms).run.run t) ((execStmts cx N env ch.stmts).run.run g) :=
  Gala.M5.lits_sim

open Gala Gala.M5 GoCore.Full in
theorem lits_sf : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat) (d : Nat),
    ExprSim ds cx P K sg d → ExprSF ds cx P K sg Q d → TailSF ds cx P K sg Q d →
    ∀ (r : Option Kind) (κ : String → Option Kind) (kb : Kind) (cov : Bool), kb.base = true →
    ∀ (sv : Spec.Val) (w : Val), KV kb sv w → ¬ UInt w →
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (k : Kind) (ch : LitChain),
    lowerLits K sg r κ kb cov arms = some (k, ch) →
    ∀ (t : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ t.toCore g env →
      (∀ y, binderOK y = true → (env.scopes.headD []).lookup y = none) →
      (litUses arms = true → SubjAt env g w) →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      SF sg Q (eszArms arms) d t g ((Spec.evalCases ds d sv arms).run.run t) ((execStmts cx N env ch.stmts).run.run g) :=
  Gala.M5.lits_sf

open Gala Gala.M5 GoCore.Full in
theorem lcov_of_lowerLits : ∀ {K : Nat} {sg : Sigs} {r : Option Kind} {κ : String → Option Kind} {kb : Kind}
    {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} {k : Kind} {ch : LitChain},
    lowerLits K sg r κ kb (litCov arms) arms = some (k, ch) → kb.base = true → ∀ {sv : Spec.Val},
    valKind sv = some kb → LCov sv arms :=
  Gala.M5.lcov_of_lowerLits

open Gala Gala.M5 GoCore.Full in
theorem name_lowerFun : lowerFun 200 (progSigs litDs) "name" nameF = some nameBody :=
  Gala.M5.name_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem size_lowerFun : lowerFun 200 (progSigs litDs) "size" sizeF = some sizeBody :=
  Gala.M5.size_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem bl_lowerFun : lowerFun 200 (progSigs litDs) "bl" blF = some blBody :=
  Gala.M5.bl_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem pz_lowerFun : lowerFun 200 (progSigs litDs) "pz" pzF = some pzBody :=
  Gala.M5.pz_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem pz_spec_1 : ∃ s', (Spec.eval litDs 9 (pzCall 5)).run.run { pick996Core with steps := 30 } =
    (.ok (.int 1), s') :=
  Gala.M5.pz_spec_1

open Gala Gala.M5 GoCore.Full in
theorem pz_spec_panic : ∃ s', (Spec.eval litDs 9 (pzCall 0)).run.run { pick996Core with steps := 30 } =
    (.error (.panic .divide "runtime error: integer divide by zero"), s') :=
  Gala.M5.pz_spec_panic

open Gala Gala.M5 GoCore.Full in
theorem pz_gocore_1 : ∀ (g : St), g.cells = #[] → g.types = #[] → g.out = "" → (progSigs litDs).S * 30 ≤ g.steps →
    ∀ (N : Nat), N ≥ 200 * 9 →
    ∃ g', (evalExpr (buildCtx (progOf [] [] litFs)) N pick996Env (pzCallG 5)).run.run g = (.ok (.int intTy 1), g') :=
  Gala.M5.pz_gocore_1

open Gala Gala.M5 GoCore.Full in
theorem pz_gocore_panic : ∀ (g : St), g.cells = #[] → g.types = #[] → g.out = "" → (progSigs litDs).S * 30 ≤ g.steps →
    ∀ (N : Nat), N ≥ 200 * 9 →
    ∃ g', (evalExpr (buildCtx (progOf [] [] litFs)) N pick996Env (pzCallG 0)).run.run g =
      (.error (.panic (.str .string "runtime error: integer divide by zero") true), g') :=
  Gala.M5.pz_gocore_panic

open Gala Gala.M5 GoCore.Full in
theorem lit_lowerProg : lowerProg 200 litDs = some (progOf [] [] litFs) :=
  Gala.M5.lit_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem litTest_neg : ∀ (cx : Ctx) (n : Nat) (env : Env) (g : St), Predeclared cx env →
    ∀ {scell : Nat}, env.lookup subjName = some scell →
    (g.cells[scell]? = some (.int intTy (-5)) →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.int (-5)))).run.run g = (.ok (.bool t true), g)) ∧
    (g.cells[scell]? = some (.int intTy 5) →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.int (-5)))).run.run g = (.ok (.bool t false), g)) :=
  Gala.M5.litTest_neg

open Gala Gala.M5 GoCore.Full in
theorem litTest_str : ∀ (cx : Ctx) (n : Nat) (env : Env) (g : St), Predeclared cx env →
    ∀ {scell : Nat}, env.lookup subjName = some scell →
    (g.cells[scell]? = some (.str .string "é") →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.str "é"))).run.run g = (.ok (.bool t true), g)) ∧
    (g.cells[scell]? = some (.str .string "e") →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.str "é"))).run.run g = (.ok (.bool t false), g)) :=
  Gala.M5.litTest_str

open Gala Gala.M5 GoCore.Full in
theorem retMatch_sim : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (d : Nat),
    TailSim ds cx P K sg d →
    ∀ (κ : String → Option Kind) (x : Spec.Expr) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
      (k : Kind) (ls : List Stmt), lowerT K sg (some k) κ (.mtch x arms) = some (k, ls) →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps →
    ∀ (N : Nat), K * (d + 1) + 3 ≤ N →
    ResT sg.S (· = ·) (some k) k s g ((Spec.eval ds (d + 1) (.ret (some (.mtch x arms)))).run.run s)
      ((execStmts cx N env ls).run.run g) :=
  Gala.M5.retMatch_sim

open Gala Gala.M5 GoCore.Full in
theorem retMatch_sf : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat) (d : Nat),
    TailSF ds cx P K sg Q d →
    ∀ (κ : String → Option Kind) (x : Spec.Expr) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
      (k : Kind) (ls : List Stmt), lowerT K sg (some k) κ (.mtch x arms) = some (k, ls) →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env →
    ∀ (N : Nat), K * (d + 1) + 3 ≤ N →
    SF sg Q (esz (.ret (some (.mtch x arms)))) (d + 1) s g
      ((Spec.eval ds (d + 1) (.ret (some (.mtch x arms)))).run.run s) ((execStmts cx N env ls).run.run g) :=
  Gala.M5.retMatch_sf

open Gala Gala.M5 GoCore.Full in
theorem env_lowerFun : lowerFun 200 (progSigs envDs) "describeEnv" envF = some envBody :=
  Gala.M5.env_lowerFun

open Gala Gala.M5 GoCore.Full in
theorem env_spec_home : ∃ s', (Spec.eval envDs 9 (envCall "HOME")).run.run { pick996Core with steps := 30 } =
    (.ok (.str "home directory"), s') :=
  Gala.M5.env_spec_home

open Gala Gala.M5 GoCore.Full in
theorem env_gocore_home : ∀ (g : St), g.cells = #[] → g.types = #[] → g.out = "" → (progSigs envDs).S * 30 ≤ g.steps →
    ∀ (N : Nat), N ≥ 200 * 9 →
    ∃ ty g', (evalExpr (buildCtx (progOf [] [] envFs)) N pick996Env (envCallG "HOME")).run.run g = (.ok (.str ty "home directory"), g') :=
  Gala.M5.env_gocore_home

open Gala Gala.M5 GoCore.Full in
theorem env_lowerProg : lowerProg 200 envDs = some (progOf [] [] envFs) :=
  Gala.M5.env_lowerProg

open Gala Gala.M5 GoCore.Full in
theorem println_correct : ∀ (ds : Spec.Decls) (c : Ctx) (n : Nat), 5 ≤ n → ∀ (g : St) {vs : List Spec.Val}
    {ws : List Val}, BRel vs ws →
    ∃ t r, Spec.Print.println ds vs = .ok t ∧
      (fmtCall c n "Println" ws).run.run g = (.ok r, { g with out := g.out ++ t }) :=
  Gala.M5.println_correct

open Gala Gala.M5 GoCore.Full in
theorem println_inst : ∀ (c : Ctx) (g : St),
    Spec.Print.println printDs [.int (-42), .bool true, .str "héllo"] = .ok "-42 true héllo\n" ∧
    ∃ r, (fmtCall c 5 "Println" [.int intTy (-42), .bool .bool true, .str .string "héllo"]).run.run g =
      (.ok r, { g with out := g.out ++ "-42 true héllo\n" }) :=
  Gala.M5.println_inst

open Gala Gala.M5 GoCore.Full in
theorem println_empty : ∀ (c : Ctx) (g : St),
    Spec.Print.println printDs [] = .ok "\n" ∧
    ∃ r, (fmtCall c 5 "Println" []).run.run g = (.ok r, { g with out := g.out ++ "\n" }) :=
  Gala.M5.println_empty

open Gala Gala.M5 GoCore.Full in
theorem main_correct : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs),
    FunRel K sg ds cx P → 11 ≤ K → cx.pkgs.get? "fmt" = none →
    ∀ (F : Spec.Func) (lb : List Stmt), lowerMain K ds sg F = some lb → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg (fun _ => none) s.toCore g env → (mainPrints F = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → sg.S * s.steps ≤ g.steps → ∀ (d : Nat),
    ∀ N ≥ K * d + 1, MainRes sg.S s g ((Spec.eval ds d F.body).run.run s) ((execStmts cx N env lb).run.run g) :=
  Gala.M5.main_correct

open Gala Gala.M5 GoCore.Full in
theorem factMain_lowerMain : lowerMain 11 factDs factSg factMainF = some factMainGo :=
  Gala.M5.factMain_lowerMain

open Gala Gala.M5 GoCore.Full in
theorem factMain_body3 : Body3 factMainGo :=
  Gala.M5.factMain_body3

open Gala Gala.M5 GoCore.Full in
theorem factMain_gc : declAt (Order.gc factProgGo) 0 0 1 = some (.func "main" none [] mainSig (some factMainGo)) :=
  Gala.M5.factMain_gc

open Gala Gala.M5 GoCore.Full in
theorem print_div_call_not_body3 :
    body3S (printS [.binary "/" (.ident "x") (.ident "z"), .call (.ident "f") [.ident "x"] false]) = false :=
  Gala.M5.print_div_call_not_body3

open Gala Gala.M5 GoCore.Full Hoist in
theorem scanFmtArgs_eq : ∀ (s : Scope) (es : List Expr), CSs es → FitsEs s es →
    noSlots (scanFmtArgs s es) = canonFmt es :=
  Gala.M5.scanFmtArgs_eq

open Gala Gala.M5 GoCore.Full in
theorem main_sf : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat) (pr : Bool),
    FunRel K sg ds cx P → 11 ≤ K → KszOK ds Q → PrintlnDs ds → cx.pkgs.get? "fmt" = none → ∀ d,
    MStmtSF ds cx P K sg Q pr d ∧ MListSF ds cx P K sg Q pr d ∧ MBlockSF ds cx P K sg Q pr d ∧ MIfSF ds cx P K sg Q pr d :=
  Gala.M5.main_sf

open Gala Gala.M5 GoCore.Full in
theorem main_fuel : ∀ (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat),
    FunRel K sg ds cx P → 11 ≤ K → KszOK ds Q → cx.pkgs.get? "fmt" = none →
    ∀ (F : Spec.Func) (lb : List Stmt), lowerMain K ds sg F = some lb → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg (fun _ => none) s.toCore g env → (mainPrints F = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → ∀ (d : Nat), s.steps ≤ d → Q * (g.steps + 1) + esz F.body ≤ s.steps →
    ((Spec.eval ds d F.body).run.run s).1 = .error .fuel →
    ∀ N ≥ K * d + 1, ((execStmts cx N env lb).run.run g).1 = .error .fuel :=
  Gala.M5.main_fuel

open Gala Gala.M5 GoCore.Full in
theorem lowerProgram_funRel : ∀ {K : Nat} {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    ∃ ds, Spec.collect (Spec.foldConstants p) = (ds, []) ∧ FunRel K (progSigs ds (progFmt q)) ds (buildCtx q) "main" :=
  Gala.M5.lowerProgram_funRel

open Gala Gala.M5 GoCore.Full in
theorem lowerProgram_gc : ∀ {K : Nat} {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    Order.gc q = q :=
  Gala.M5.lowerProgram_gc

open Gala Gala.M5 GoCore.Full in
theorem program_correct : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    ∀ {ord : Order}, ord q = q → ∀ {n : Nat}, ((Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) →
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt ord q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt ord q m m).1 :=
  Gala.M5.program_correct

open Gala Gala.M5 GoCore.Full in
theorem program_diverge : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    ∀ {ord : Order}, ord q = q → (∀ n, (Spec.run p n).1 = .fuel) → ∀ m, (runProgramAt ord q m m).1 = .fuel :=
  Gala.M5.program_diverge

open Gala Gala.M5 GoCore.Full in
theorem program_correct_gc : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    ∀ (n : Nat), ((Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) →
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 :=
  Gala.M5.program_correct_gc

open Gala Gala.M5 GoCore.Full in
theorem program_diverge_gc : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    (∀ n, (Spec.run p n).1 = .fuel) → ∀ m, (runProgramAt .gc q m m).1 = .fuel :=
  Gala.M5.program_diverge_gc

open Gala Gala.M5 GoCore.Full in
theorem factQ_eq : factQ = factProgGo :=
  Gala.M5.factQ_eq

open Gala Gala.M5 GoCore.Full in
theorem fact_lowerProgram : lowerProgram 11 factProg = some factQ :=
  Gala.M5.fact_lowerProgram

open Gala Gala.M5 GoCore.Full in
theorem fact_spec_run : Spec.run factProg 120 = (.ok, "3628800\n") :=
  Gala.M5.fact_spec_run

open Gala Gala.M5 GoCore.Full in
theorem fact_program : ∀ m, 12 * 120 + 3 ≤ m → runProgramAt .gc factQ m m = (.ok, "3628800\n") :=
  Gala.M5.fact_program

open Gala Gala.M5 GoCore.Full in
theorem spinM_lowerProgram : lowerProgram 11 spinProg = some spinQ :=
  Gala.M5.spinM_lowerProgram

open Gala Gala.M5 GoCore.Full in
theorem spinM_spec_diverges : ∀ n, (Spec.run spinProg n).1 = .fuel :=
  Gala.M5.spinM_spec_diverges

open Gala Gala.M5 GoCore.Full in
theorem spin_program_diverges : ∀ m, (runProgramAt .gc spinQ m m).1 = .fuel :=
  Gala.M5.spin_program_diverges

open Gala Gala.M5 GoCore.Full in
theorem big_lowerProgram : lowerProgram 11 bigProg = none :=
  Gala.M5.big_lowerProgram

open Gala Gala.M5 GoCore.Full in
theorem litsE_pat : litsE (.mtch (.name "n") [(.lit (.int (2 ^ 63)), none, .lit (.int 0))]) = false ∧
    litsE (.binary "+" (.lit (.int (-2 ^ 63))) (.lit (.int (2 ^ 63 - 1)))) = true :=
  Gala.M5.litsE_pat

open Gala Gala.M5 GoCore.Full in
theorem sprintf_correct : ∀ (ds : Spec.Decls) (c : Ctx) (g : St) {ps : List IPart} {vs : List Spec.Val}
    {ws : List Val}, IRel ps vs ws → ∀ (n : Nat), 7 + (fmtChars ps).length ≤ n → ∀ (ft : Ty),
    ∃ t, Spec.Print.interp ds vs = .ok t ∧
      (fmtCall c n "Sprintf" (.str ft (fmtLit ps) :: ws)).run.run g = (.ok [.str .string t], g) :=
  Gala.M5.sprintf_correct

open Gala Gala.M5 GoCore.Full in
theorem sprintf_inst : ∀ (c : Ctx) (g : St),
    fmtLit sprintfPs = "n=%d%% done %t %s" ∧
    Spec.Print.interp printDs [.str "n=", .int (-42), .str "% done ", .bool true, .str " ", .str "héllo"] =
      .ok "n=-42% done true héllo" ∧
    (fmtCall c 40 "Sprintf" [.str .string "n=%d%% done %t %s", .int intTy (-42), .bool .bool true,
      .str .string "héllo"]).run.run g = (.ok [.str .string "n=-42% done true héllo"], g) :=
  Gala.M5.sprintf_inst

open Gala Gala.M5 GoCore.Full in
theorem lowerProg_fmt : ∀ {K : Nat} {ds : Spec.Decls} {p : Program}, lowerProg K ds = some p →
    ∃ fs, p = progOf (progStructs ds) (progSealeds ds) fs (progFmt p) ∧
      (progFmt p = true ↔ ∃ d ∈ fs, fmtSs d.2.2 = true) :=
  Gala.M5.lowerProg_fmt

open Gala Gala.M5 GoCore.Full in
theorem lowerProgram_fmt : ∀ {K : Nat} {p : Spec.Program} {q : Program}, lowerProgram K p = some q →
    ∃ ds fs, q = progOf (progStructs ds) (progSealeds ds) fs (progFmt q) ∧
      (progFmt q = true ↔ ∃ d ∈ fs, fmtSs d.2.2 = true) :=
  Gala.M5.lowerProgram_fmt

open Gala Gala.M5 GoCore.Full in
theorem lowerMain_fmt : ∀ {K : Nat} {ds : Spec.Decls} {sg : Sigs} {F : Spec.Func} {lb : List Stmt},
    lowerMain K ds sg F = some lb → mainPrints F = true → fmtSs lb = true :=
  Gala.M5.lowerMain_fmt

open Gala Gala.M5 GoCore.Full in
theorem pct_lowerC : lowerC 11 incSg (fun _ => none) pctE = some (.str, .strLit "100% sure") :=
  Gala.M5.pct_lowerC

open Gala Gala.M5 GoCore.Full in
theorem pct_spec_ok : (Spec.eval incDs 2 pctE).run.run { incCore with steps := 10 } =
    (.ok (.str "100% sure"), { incCore with steps := 8 }) :=
  Gala.M5.pct_spec_ok

open Gala Gala.M5 GoCore.Full in
theorem pct_gocore : ∃ t g', (evalExpr incCtx 22 incEnv (.strLit "100% sure")).run.run incSt =
    (.ok (.str t "100% sure"), g') :=
  Gala.M5.pct_gocore

open Gala Gala.M5 GoCore.Full in
theorem sinc_lowerC : lowerC 20 fmtSg (fun _ => none) sincE = some (.str, sincG) :=
  Gala.M5.sinc_lowerC

open Gala Gala.M5 GoCore.Full in
theorem sinc_fmt : fmtLit sincPs = "%d and %d" :=
  Gala.M5.sinc_fmt

open Gala Gala.M5 GoCore.Full in
theorem sinc_funRel : FunRel 20 fmtSg incDs (buildCtx fmtQ) "main" :=
  Gala.M5.sinc_funRel

open Gala Gala.M5 GoCore.Full in
theorem sinc_spec_ok : (Spec.eval incDs 5 sincE).run.run { incCore with steps := 11 } =
    (.ok (.str "6 and 7"), { incCore with steps := 3 }) :=
  Gala.M5.sinc_spec_ok

open Gala Gala.M5 GoCore.Full in
theorem sinc_gocore : ∃ t g', (evalExpr (buildCtx fmtQ) 100 incEnv sincG).run.run sincSt =
    (.ok (.str t "6 and 7"), g') :=
  Gala.M5.sinc_gocore

open Gala Gala.M5 GoCore.Full in
theorem cmp_body3 : body3Ss [.ret [cmpOkG]] = true :=
  Gala.M5.cmp_body3

open Gala Gala.M5 GoCore.Full in
theorem cmp_not_body3 : body3Ss [.ret [cmpBadG]] = false :=
  Gala.M5.cmp_not_body3

open Gala Gala.M5 GoCore.Full in
theorem cmpOk_lowerC : lowerC 40 fmtSg xyKappa cmpOkE = some (.str, cmpOkG) :=
  Gala.M5.cmpOk_lowerC

open Gala Gala.M5 GoCore.Full in
theorem cmpBad_lowerC : lowerC 40 fmtSg xyKappa cmpBadE = some (.str, cmpBadG) :=
  Gala.M5.cmpBad_lowerC

open Gala GoCore.Full in
theorem progEq_sound : ∀ {a b : Program}, progEq a b = true → a = b :=
  Gala.GoCore.Full.progEq_sound

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validate_correct : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, validate K p q = true →
    ∀ (n : Nat), ((Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) →
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 :=
  Gala.M6.validate_correct

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validate_diverge : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, validate K p q = true →
    (∀ n, (Spec.run p n).1 = .fuel) → ∀ m, (runProgramAt .gc q m m).1 = .fuel :=
  Gala.M6.validate_diverge

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem progEq_refl_fact : progEq factProgGo factProgGo = true :=
  Gala.M6.progEq_refl_fact

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem progEq_refl_sw : progEq swProg swProg = true :=
  Gala.M6.progEq_refl_sw

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem fact_validates : validate 11 factProg factProgGo = true :=
  Gala.M6.fact_validates

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem evalExpr_ctree : ∀ (c : Ctx) (env : Env) (e : Expr) (v : Int), cval e = some v → ∀ (N : Nat) (g : St),
    (height e ≤ N → (evalExpr c N env e).run.run g = (.ok (uint v), g)) ∧
    (N < height e → ((evalExpr c N env e).run.run g).1 = .error .fuel) :=
  Gala.M6.evalExpr_ctree

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem execStmts_fold_lit : ∀ (c : Ctx) (env : Env) (ss : List Stmt) {d d' : Nat}, d + foldDepth ss ≤ d' →
    GSim 0 (execStmts c d env (foldSs ss)) (execStmts c d' env ss) :=
  Gala.M6.execStmts_fold_lit

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem execStmts_fold_tree : ∀ (c : Ctx) (env : Env) (ss : List Stmt) (d : Nat),
    GSim 0 (execStmts c d env ss) (execStmts c d env (foldSs ss)) :=
  Gala.M6.execStmts_fold_tree

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validateFold_correct : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, validateFold K p q = true →
    ∀ (n : Nat), ((Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) →
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 + foldDepthOf q ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 :=
  Gala.M6.validateFold_correct

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validateFold_diverge : ∀ {K : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program}, validateFold K p q = true →
    (∀ n, (Spec.run p n).1 = .fuel) → ∀ m, (runProgramAt .gc q m m).1 = .fuel :=
  Gala.M6.validateFold_diverge

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem fact_validatesFold : validateFold 11 factProg factProgGo = true :=
  Gala.M6.fact_validatesFold

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem sum_fold : foldSs sumCli = sumLow ∧ sumCli ≠ sumLow ∧ foldDepth sumCli = 2 :=
  Gala.M6.sum_fold

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem foldable_2p63 : foldable (.binary "<<" (.intLit 1) (.intLit 63)) = false :=
  Gala.M6.foldable_2p63

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem foldable_neg2p63 : foldable (neg (.binary "<<" (.intLit 1) (.intLit 63))) = true :=
  Gala.M6.foldable_neg2p63

open Gala Gala.M5 GoCore.Full in
theorem funcArgs_resolve : ∀ (ds : Spec.Decls) (d : Nat) (F : Spec.Func) (args args' : List Spec.Expr),
    (∀ j < F.params.length, ∃ t, (F.params.map (·.type)).getD j none = some (.name t)) →
    resolveArgs (some (F.params.map (·.name), F.defaults)) args = some args' → ∀ (s : Spec.St),
    AgreeF ((Spec.funcArgs ds d F args).run.run s) ((Spec.evalList ds d args').run.run s) :=
  Gala.M5.funcArgs_resolve

open Gala Gala.M5 GoCore.Full in
theorem resolveArgs_argSlots_error : ∀ {names : List String} {dflts : List (Option Spec.Expr)} {args : List Spec.Expr}
    {e : Spec.Stop}, Spec.argSlots names args = .error e → resolveArgs (some (names, dflts)) args = none :=
  Gala.M5.resolveArgs_argSlots_error

open Gala Gala.M5 GoCore.Full in
theorem resolve_pins :
    resolveArgs (some describeAr) [.named "role" (strArg "designer"), .named "name" (strArg "Bob"), .named "age" (intArg 25)] =
      some [strArg "Bob", intArg 25, strArg "designer"] ∧
    resolveArgs (some divideAr) [.named "divisor" (intArg 4), .named "dividend" (intArg 20)] = some [intArg 20, intArg 4] ∧
    resolveArgs (some greetAr) [strArg "World"] = some [strArg "World", strArg "Hello", strArg "!"] ∧
    resolveArgs (some greetAr) [strArg "World", .named "punctuation" (strArg "?")] =
      some [strArg "World", strArg "Hello", strArg "?"] ∧
    resolveArgs (some divideAr) [.named "divisor" (showCall 4), .named "dividend" (showCall 20)] = none ∧
    resolveArgs (some divideAr) [.named "dividend" (intArg 1), .named "dividend" (intArg 2)] = none ∧
    resolveArgs (some divideAr) [.named "dividend" (intArg 1), .named "quotient" (intArg 2)] = none ∧
    resolveArgs (some divideAr) [.named "dividend" (intArg 1), intArg 2] = none ∧
    resolveArgs (some divideAr) [intArg 1] = none ∧
    resolveArgs (some divideAr) [intArg 1, intArg 2, intArg 3] = none :=
  Gala.M5.resolve_pins

open Gala Gala.M5 GoCore.Full in
theorem resolve_lower_pins :
    lowerC 11 resolveSg (fun _ => none) (.call (.name "greet") [strArg "World", .named "punctuation" (strArg "?")]) =
      some (.str, .call (.ident "greet") [.strLit "World", .strLit "Hello", .strLit "?"] false) ∧
    lowerC 11 resolveSg (fun x => if x = "greet" then some .int else none)
      (.call (.name "greet") [strArg "World", .named "punctuation" (strArg "?")]) = none ∧
    lowerC 11 resolveSg (fun _ => none) (.call (.name "divide") [.named "divisor" (showCall 4), .named "dividend" (showCall 20)]) =
      none :=
  Gala.M5.resolve_lower_pins

open Gala Gala.M5 GoCore.Full in
theorem resolve_run :
    AgreeF ((Spec.funcArgs describeDs 1 describeF describeArgs).run.run resolveSt)
      ((Spec.evalList describeDs 1 [strArg "Bob", intArg 25, strArg "designer"]).run.run resolveSt) ∧
    (Spec.funcArgs describeDs 1 describeF describeArgs).run.run resolveSt =
      (.ok [.str "Bob", .int 25, .str "designer"], { resolveSt with steps := 7 }) :=
  Gala.M5.resolve_run

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem initLoop_sim : ∀ (c : Ctx) (k : Nat) {d d' : Nat}, d ≤ d' → GSim k (initLoop c d) (initLoop c d') :=
  Gala.M5.initLoop_sim

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem initCheck_sound : ∀ {q : Program} {d f : Nat} {σ : St}, initCheck q d f = some σ →
    ∀ {d' f' : Nat}, d ≤ d' → f ≤ f' →
      initRun q d' f' = (.ok (), shift (f' - f) σ) ∧ footOK (shift (f' - f) σ) = true :=
  Gala.M6.initCheck_sound

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem initCheck_cells : ∀ {q : Program} {d f : Nat} {σ : St}, initCheck q d f = some σ →
    ∀ {d' f' : Nat}, d ≤ d' → f ≤ f' →
      (initRun q d' f').2.cells = σ.cells ∧ (initRun q d' f').2.globals = σ.globals ∧
        (initRun q d' f').2.maps = σ.maps ∧ (initRun q d' f').2.out = "" :=
  Gala.M6.initCheck_cells

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem funRel_tr : ∀ {c c' : Ctx}, c'.pkgs.get? "main" = c.pkgs.get? "main" →
    ∀ {K : Nat} {sg : Sigs} {ds : Spec.Decls}, FunRel K sg ds c "main" →
      ∀ {ps : PkgCtx}, StdOptOK c' ps → c'.pkgs.get? "fmt" = none → FunRel K sg ds c' "main" :=
  Gala.M6.funRel_tr

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem stdOptOKb_sound : ∀ {c : Ctx}, stdOptOKb c = true → ∃ p, StdOptOK c p :=
  Gala.M6.stdOptOKb_sound

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem mainEqb_sound : ∀ {lq gq : Program}, mainEqb lq gq = true →
    (buildCtx gq).pkgs.get? "main" = (buildCtx lq).pkgs.get? "main" :=
  Gala.M6.mainEqb_sound

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem buildPkg_names : ∀ (n n' : Std.HashMap String String) (p : Package),
    (∀ f ∈ p.files, ∀ i ∈ f.imports, importName n i = importName n' i) → buildPkg n p = buildPkg n' p :=
  Gala.M6.buildPkg_names

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem runProgramAt_init : ∀ (q : Program) (d f : Nat),
    runProgramAt .gc q d f = finish (match initRun q d f with
      | (.ok (), σ) => (tryCatch (mainCall (buildCtx (Order.gc q)) d) (endH (buildCtx (Order.gc q)) d)).run.run σ
      | (.error e, σ) => (endH (buildCtx (Order.gc q)) d e).run.run σ) :=
  Gala.M6.runProgramAt_init

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem init_end : ∀ {q : Program} {D S : Nat} {σ : St}, initCheck q D S = some σ → ∀ {d f : Nat}, D ≤ d → S ≤ f →
    initRun q d f = (.ok (), shift (f - S) σ) ∧ (shift (f - S) σ).out = "" ∧ (shift (f - S) σ).defers = [] ∧
      Sync (shift (f - S) σ) ∧ f - S ≤ (shift (f - S) σ).steps :=
  Gala.M6.init_end

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validateStd_correct : ∀ {K D S : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program},
    validateStd K D S p q = true → ∀ (n : Nat),
    ((Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) →
    ∀ m, max D ((K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 + S) ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 :=
  Gala.M6.validateStd_correct

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validateStd_diverge : ∀ {K D S : Nat}, 11 ≤ K → ∀ {p : Spec.Program} {q : Program},
    validateStd K D S p q = true → (∀ n, (Spec.run p n).1 = .fuel) → ∀ m, (runProgramAt .gc q m m).1 = .fuel :=
  Gala.M6.validateStd_diverge

open Gala Gala.M5 Gala.M6 GoCore.Full in
theorem validateStd_of : ∀ {p : Spec.Program} {q lq : Program} {cap K D S : Nat} {σ : St},
    leastK p cap = some (K, lq) → initReport q = .ok (D, S, σ) → stdRoute lq q = true →
      validateStd K D S p q = true :=
  Gala.M6.validateStd_of

end Gala.Statements
