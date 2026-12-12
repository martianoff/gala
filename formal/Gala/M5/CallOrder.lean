/-
  # M5, step 3a: the orders a lowered body with calls allows

  docs/FORMAL_SEMANTICS.MD, "Evaluation order". Step 3a's theorems (`Gala/M5/Call.lean`) are
  about GoCore's evaluator as it is, left to right. GoCore's model of gc 1.25.5's order
  (`Order.gc`, the rewrite in `Gala/GoCore/Hoist.lean`) rewrites a statement only where its
  rewrite's trigger (`Hoist.triggers`) fires on the statement's events. `Body3` says no
  statement of a lowered body fires it on `canon`, the events read without a scope;
  `canon_eq` proves those are the model's events in any scope the body fits (`FitsE`: no
  name it reads may be changed by a call there, and each name it calls is a call of a
  single-result function). `gc_runs3` shows `Order.gc` runs a `Body3` body as written when
  it fits the scope the rewrite gives it (`gcScope`), a hypothesis (`FitsSs`) that step 3d
  owes for lowered programs.

  In plain words: no statement in which an operand that may panic (`/` or `%` by a
  non-literal, a shift by a non-literal count) precedes a call in the same operand list, a
  call's arguments being a list of their own (`f(x / z) + g()` is allowed: the division is
  in `f`'s arguments; `x / z + f(x)` and `g(x / z, f())` are not). The other half of the
  trigger, a read of a variable a call may change before the call, is ruled out by
  `FitsSs`, not proved here. Step 3b's IIFE (a function literal called at once) is a call
  like any other, and its body is checked the same way, as a level of its own, in the scope
  the rewrite gives it (`LitsQuiet`).

  This is about GoCore's model of gc, not real gc: real gc copies every call into a
  temporary, which agrees with the model only where the model's trigger is right; that full
  hoisting agrees with left to right is carried to M6, which needs a model of that copying.
-/
import Gala.M5.Call
import Gala.M5.StmtOrder

namespace Gala.M5

open Gala.GoCore.Full
open Gala.GoCore.Full.Hoist

/-! ## The shapes of lowered expressions, calls included -/

mutual
/-- A lowered expression's shape in GoCore: literals, names, Go's operators of step 2a,
    calls of a function by name, and a function literal called at once with no arguments
    (an IIFE: its body is checked statement by statement, `LitsQuiet`). -/
def CC : Expr → Prop
  | .ident _ | .intLit _ | .strLit _ => True
  | .paren x => CC x
  | .unary op x => op ∈ ["-", "+", "^", "!"] ∧ CC x
  | .binary _ x y => CC x ∧ CC y
  | .call (.ident _) args false => CCs args
  | .call (.funcLit _ _) [] false => True
  | _ => False
def CCs : List Expr → Prop
  | [] => True
  | a :: as => CC a ∧ CCs as
end

/-- The target of a lowered field read: a local, a call or a struct literal. -/
def selT : Expr → Bool
  | .ident _ | .call (.ident _) _ _ | .composite .. => true
  | _ => false

mutual
/-- `CC`'s shapes and step 4a's: a field read `x.F` (`x` a `selT` target), a call of a
    package's function `q.f(args)` (`std.NewImmutable(a)`), a call of a method of a field
    read `x.F.m(args)` (`x.F.Get()`), a composite literal `T{F: e, ...}` and its keyed
    elements; and step 4b's call of a method of a composite literal `C{}.m(args)`
    (`C{}.Apply(args)`, a sealed case's constructor). -/
def CS : Expr → Prop
  | .ident _ | .intLit _ | .strLit _ => True
  | .paren x => CS x
  | .unary op x => op ∈ ["-", "+", "^", "!"] ∧ CS x
  | .binary _ x y => CS x ∧ CS y
  | .call (.ident _) args false => CSs args
  | .call (.funcLit _ _) [] false => True
  | .call (.selector (.ident _) _) args false => CSs args
  | .call (.selector (.composite _ elts) _) args false => CSs elts ∧ CSs args
  | .call (.selector (.selector x _) _) args false => (CS x ∧ selT x = true) ∧ CSs args
  | .selector x _ => CS x ∧ selT x = true
  | .composite _ elts => CSs elts
  | .keyValue (.ident _) v => CS v
  | _ => False
def CSs : List Expr → Prop
  | [] => True
  | a :: as => CS a ∧ CSs as
end

/-! ## Slots, which no trigger reads

A slot (`Ev.slot`) acts only through `blocked`, which reads it only where `triggers`
fires, and `triggers` never reads one: dropping them (`noSlots`) changes no trigger
(`triggers_noSlots`). -/

/-- A level's events with every slot dropped, in it and in its O-nodes. -/
def noSlots : List Ev → List Ev
  | [] => []
  | .slot _ :: es => noSlots es
  | .read c p :: es => .read c p :: noSlots es
  | .node e p inn :: es => .node e p (noSlots inn) :: noSlots es

theorem noSlots_append : ∀ (a b : List Ev), noSlots (a ++ b) = noSlots a ++ noSlots b
  | [], _ => by simp [noSlots]
  | .slot _ :: a, b => by simp only [List.cons_append, noSlots]; exact noSlots_append a b
  | .read .. :: a, b => by simp only [List.cons_append, noSlots, noSlots_append a b]
  | .node .. :: a, b => by simp only [List.cons_append, noSlots, noSlots_append a b]

theorem innerEffect_noSlots : ∀ (l : List Ev), innerEffect (noSlots l) = innerEffect l
  | [] => by simp [noSlots]
  | .slot _ :: l => by simp only [noSlots, innerEffect_noSlots l]; simp [innerEffect]
  | .read .. :: l => by have := innerEffect_noSlots l; simp_all [noSlots, innerEffect]
  | .node .. :: l => by have := innerEffect_noSlots l; simp_all [noSlots, innerEffect]

theorem innerPanics_noSlots : ∀ (l : List Ev), innerPanics (noSlots l) = innerPanics l
  | [] => by simp [noSlots]
  | .slot _ :: l => by simp only [noSlots, innerPanics_noSlots l]; simp [innerPanics]
  | .read .. :: l => by have := innerPanics_noSlots l; simp_all [noSlots, innerPanics]
  | .node .. :: l => by have := innerPanics_noSlots l; simp_all [noSlots, innerPanics]

theorem noSlots_mkNode (e : Bool) (p : List PK) (inn rest : List Ev) :
    noSlots (mkNode e p inn :: rest) = mkNode e p (noSlots inn) :: noSlots rest := by
  simp only [mkNode, noSlots, innerEffect_noSlots, innerPanics_noSlots]

theorem noSlots_slotEv (s : Scope) (e : Expr) (evs : List Ev) : noSlots (slotEv s e evs) = [] := by
  unfold slotEv; split
  · simp [noSlots]
  · split <;> simp [noSlots]

/-- A test on the O-nodes of a level, by their flags only, reads no slot. -/
theorem any_noSlots (P : Ev → Bool) (hs : ∀ w, P (.slot w) = false) (hr : ∀ c p, P (.read c p) = false)
    (hn : ∀ e p i i', P (.node e p i) = P (.node e p i')) :
    ∀ (l : List Ev), (noSlots l).any P = l.any P
  | [] => by simp [noSlots]
  | .slot w :: l => by simp only [noSlots, List.any_cons, hs, Bool.false_or]; exact any_noSlots P hs hr hn l
  | .read c p :: l => by simp only [noSlots, List.any_cons, hr, Bool.false_or]; exact any_noSlots P hs hr hn l
  | .node e p i :: l => by simp only [noSlots, List.any_cons, hn e p (noSlots i) i, any_noSlots P hs hr hn l]

/-- **Dropping slots changes no trigger.** -/
theorem triggers_noSlots : ∀ (l : List Ev), triggers (noSlots l) = triggers l
  | [] => by simp [noSlots]
  | .slot _ :: l => by simp only [noSlots, triggers_noSlots l]; simp [triggers]
  | .read c p :: l => by
    simp only [noSlots, triggers, triggers_noSlots l, Bool.or_false]
    rw [any_noSlots _ (fun _ => rfl) (fun _ _ => rfl) (fun _ _ _ _ => rfl)]
  | .node e p i :: l => by simp only [noSlots, triggers, triggers_noSlots l, triggers_noSlots i]

/-! ## With hoisting off, the rewrite leaves them as they are -/

theorem idb {α β : Type} (a : α) (f : α → Id β) : (a >>= f : Id β) = f a := rfl

theorem idbp {α β : Type} (x : Id α) (g : α → β) : (x >>= fun p => pure (g p) : Id β) = g x := rfl

/-- The scope gc's rewrite gives a function literal's body. -/
def litScope (s : Scope) (sig : Sig) : Scope := (s.enter sig).withIfaces sig

theorem callKind_funcLit (s : Scope) (sig : Sig) (b : List Stmt) : callKind s (.funcLit sig b) = .call := rfl

mutual
/-- **The rewrite leaves its IIFEs' bodies as they are**, each in the scope it gives it
    (`litScope`). -/
def LitsQuiet (s : Scope) : Expr → Prop
  | .paren x | .unary _ x => LitsQuiet s x
  | .binary _ x y => LitsQuiet s x ∧ LitsQuiet s y
  | .call (.ident _) args _ => LitsQuietArgs s args
  | .call (.funcLit sig b) [] _ => ∀ h, (hSs (litScope s sig) b).run h = (b, h)
  | .call (.selector y _) args _ => LitsQuiet s y ∧ LitsQuietArgs s args
  | .selector x _ => LitsQuiet s x
  | .composite _ elts => LitsQuietArgs s elts
  | .keyValue _ v => LitsQuiet s v
  | _ => True
def LitsQuietArgs (s : Scope) : List Expr → Prop
  | [] => True
  | a :: as => LitsQuiet s a ∧ LitsQuietArgs s as
end

mutual
theorem hE_cs (s : Scope) (top : Bool) : ∀ (e : Expr), CS e → LitsQuiet s e → ∀ h, (hE s false top e).run h = (e, h)
  | .ident _, _, _, h | .intLit _, _, _, h | .strLit _, _, _, h => by simp [hE]; rfl
  | .paren x, hc, hq, h => by
    simp only [hE]
    show (do let x' ← hE s false top x; pure (Expr.paren x')).run h = _
    simp only [StateT.run_bind, hE_cs s top x hc hq h]; rfl
  | .unary op x, ⟨_, hc⟩, hq, h => by
    rw [hE]
    simp only [StateT.run_bind, hE_cs s false x hc hq h, Bool.false_and]
    rfl
  | .binary op x y, ⟨hx, hy⟩, ⟨qx, qy⟩, h => by
    rw [hE]
    simp [hE_cs s false x hx qx h]
    show (fun p => (Expr.binary op x p.fst, p.snd)) <$> (hE s false false y).run h = _
    rw [hE_cs s false y hy qy h]; rfl
  | .call (.ident f) args false, hc, hq, h => by
    rw [hE]
    split
    · simp only [StateT.run_bind, hEs_cs s args hc hq h, idb, Bool.false_and, Bool.false_eq_true, ite_false]
      rfl
    · simp only [StateT.run_bind, Bool.false_and, Bool.false_eq_true, ite_false]
      have hid : (hE s false false (.ident f)).run h = (.ident f, h) := by simp [hE]; rfl
      simp only [idb, StateT.run_pure, id_pure, hid, hArgs_cs s _ args hc hq h]
  | .call (.funcLit sig b) [] false, _, hq, h => by
    rw [hE, callKind_funcLit]
    simp only [StateT.run_bind, Bool.false_and, Bool.false_eq_true, ite_false]
    have hid : (hE s false false (.funcLit sig b)).run h = (.funcLit sig b, h) := by
      simp only [hE, StateT.run_bind]
      rw [show (s.enter sig).withIfaces sig = litScope s sig from rfl, hq h]
      rfl
    simp only [idb, StateT.run_pure, id_pure, hid]
    rfl
  | .call (.selector (.ident q) m) args false, hc, hq, h => by
    rw [hE]
    split
    · simp only [StateT.run_bind, hEs_cs s args hc hq.2 h, idb, Bool.false_and, Bool.false_eq_true, ite_false]
      rfl
    · simp only [StateT.run_bind, Bool.false_and, Bool.false_eq_true, ite_false]
      have hid : (hE s false false (.selector (.ident q) m)).run h = (.selector (.ident q) m, h) := by
        simp [hE]; rfl
      simp only [idb, StateT.run_pure, id_pure, hid, hArgs_cs s _ args hc hq.2 h]
  | .call (.selector (.selector x F) m) args false, ⟨hc, hca⟩, hq, h => by
    rw [hE]
    split
    · simp only [StateT.run_bind, hEs_cs s args hca hq.2 h, idb, Bool.false_and, Bool.false_eq_true, ite_false]
      rfl
    · simp only [StateT.run_bind, Bool.false_and, Bool.false_eq_true, ite_false]
      have hid : (hE s false false (.selector (.selector x F) m)).run h = (.selector (.selector x F) m, h) := by
        simp only [hE]
        show (do let x' ← hE s false false (.selector x F); pure (Expr.selector x' m)).run h = _
        simp only [StateT.run_bind, hE_cs s false (.selector x F) hc hq.1 h]; rfl
      simp only [idb, StateT.run_pure, id_pure, hid, hArgs_cs s _ args hca hq.2 h]
  | .call (.selector (.composite t elts) m) args false, ⟨hc, hca⟩, hq, h => by
    rw [hE]
    split
    · simp only [StateT.run_bind, hEs_cs s args hca hq.2 h, idb, Bool.false_and, Bool.false_eq_true, ite_false]
      rfl
    · simp only [StateT.run_bind, Bool.false_and, Bool.false_eq_true, ite_false]
      have hid : (hE s false false (.selector (.composite t elts) m)).run h = (.selector (.composite t elts) m, h) := by
        simp only [hE]
        show (do let x' ← hE s false false (.composite t elts); pure (Expr.selector x' m)).run h = _
        simp only [StateT.run_bind, hE_cs s false (.composite t elts) hc hq.1 h]; rfl
      simp only [idb, StateT.run_pure, id_pure, hid, hArgs_cs s _ args hca hq.2 h]
  | .selector x f, ⟨hc, _⟩, hq, h => by
    simp only [hE]
    show (do let x' ← hE s false false x; pure (Expr.selector x' f)).run h = _
    simp only [StateT.run_bind, hE_cs s false x hc hq h]; rfl
  | .composite t elts, hc, hq, h => by
    simp only [hE]
    show (do let es ← hEs s false elts; pure (Expr.composite t es)).run h = _
    simp only [StateT.run_bind, hEs_cs s elts hc hq h]; rfl
  | .keyValue (.ident k) v, hc, hq, h => by
    simp only [hE]
    show (do let v' ← hE s false false v; pure (Expr.keyValue (.ident k) v')).run h = _
    simp only [StateT.run_bind, hE_cs s false v hc hq h]; rfl
theorem hEs_cs (s : Scope) : ∀ (es : List Expr), CSs es → LitsQuietArgs s es → ∀ h, (hEs s false es).run h = (es, h)
  | [], _, _, h => rfl
  | e :: es, ⟨he, hes⟩, ⟨qe, qes⟩, h => by
    simp only [hEs, StateT.run_bind, hE_cs s false e he qe h, idb, hEs_cs s es hes qes h]; rfl
theorem hArgs_cs (s : Scope) (iface : Bool) : ∀ (es : List Expr), CSs es → LitsQuietArgs s es → ∀ h,
    (hArgs s false iface es).run h = (es, h)
  | [], _, _, h => rfl
  | e :: es, ⟨he, hes⟩, ⟨qe, qes⟩, h => by
    simp only [hArgs, StateT.run_bind, hE_cs s false e he qe h, Bool.false_and, Bool.false_eq_true, ite_false,
      idb, StateT.run_pure, id_pure, hArgs_cs s iface es hes qes h]
end

/-! ## Statements no trigger fires on -/

theorem blocked_off {evs : List Ev} (h : triggers evs = false) : blocked evs = none := by
  simp [blocked, h]

theorem hOperands_ccs (s : Scope) (top : Bool) : ∀ (es : List Expr), CSs es → LitsQuietArgs s es → ∀ h,
    (hOperands s false top es).run h = (es, h)
  | [], _, _, h => rfl
  | e :: es, ⟨he, hes⟩, ⟨qe, qes⟩, h => by
    simp only [hOperands, StateT.run_bind, hE_cs s _ e he qe h, idb, hEs_cs s es hes qes h]; rfl

theorem hOperands_cc (s : Scope) (top : Bool) (le : Expr) (hc : CS le) (hq : LitsQuiet s le) (h : HState) :
    (hOperands s false top [le]).run h = ([le], h) :=
  hOperands_ccs s top [le] ⟨hc, trivial⟩ ⟨hq, trivial⟩ h

/-- The value of a lowered declaration `var x = e`. -/
def declExpr? : Decl → Option (String × Expr)
  | .value false [.mk [x] none [e]] => some (x, e)
  | _ => none

theorem declExpr?_some {d : Decl} {x : String} {e : Expr} (h : declExpr? d = some (x, e)) :
    d = .value false [.mk [x] none [e]] := by
  unfold declExpr? at h; split at h
  · simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h; rfl
  · cases h

/-- A lowered declaration of a zero value, `var x T` (a guard's temporary, step 4c2). -/
def declVar? : Decl → Option (String × Expr)
  | .value false [.mk [x] (some t) []] => some (x, t)
  | _ => none

theorem declVar?_some {d : Decl} {x : String} {t : Expr} (h : declVar? d = some (x, t)) :
    d = .value false [.mk [x] (some t) []] := by
  unfold declVar? at h; split at h
  · simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h; rfl
  · cases h

/-- A lowered declaration with a type and a value, `var x T = e` (a loop step's
    temporary, M6). -/
def declTV? : Decl → Option (String × Expr × Expr)
  | .value false [.mk [x] (some t) [e]] => some (x, t, e)
  | _ => none

theorem declTV?_some {d : Decl} {x : String} {t e : Expr} (h : declTV? d = some (x, t, e)) :
    d = .value false [.mk [x] (some t) [e]] := by
  unfold declTV? at h; split at h
  · simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl, rfl⟩ := h; rfl
  · cases h

/-- The scope after a lowered statement, as gc's rewrite threads it. -/
def afterS (s : Scope) : Stmt → Scope
  | .decl d => match declExpr? d with
    | some (x, _) => s.bind [x]
    | none => match declVar? d with
      | some (x, _) => s.bind [x]
      | none => match declTV? d with
        | some (x, _, _) => s.bind [x]
        | none => s
  | .assign tok lhs _ => if tok == ":=" then s.bind (declaredBy lhs) else s
  | _ => s

/-- A name, as a target of a lowered assignment. -/
def isIdentE : Expr → Bool
  | .ident _ => true
  | _ => false

theorem idents_map : ∀ (es : List Expr), es.all isIdentE = true → ∃ xs : List String, es = xs.map .ident
  | [], _ => ⟨[], rfl⟩
  | e :: es, h => by
    simp only [List.all_cons, Bool.and_eq_true] at h
    obtain ⟨xs, rfl⟩ := idents_map es h.2
    cases e
    case ident x => exact ⟨x :: xs, rfl⟩
    all_goals simp [isIdentE] at h

theorem idents_cc (s : Scope) : ∀ (xs : List String), CSs (xs.map .ident) ∧ LitsQuietArgs s (xs.map .ident)
  | [] => ⟨trivial, trivial⟩
  | _ :: xs => ⟨⟨trivial, (idents_cc s xs).1⟩, ⟨trivial, (idents_cc s xs).2⟩⟩

mutual
/-- **No statement fires gc's trigger**, in scope `s`: each is a lowered declaration,
    `return`, `if` or block of lowered expressions (`CC`), the events of its operands
    (`scanOperands`, `scanE`) do not trigger the rewrite (`Hoist.triggers`), and the rewrite
    leaves its IIFEs' bodies as they are (`LitsQuiet`). -/
def NoTrigS (s : Scope) : Stmt → Prop
  | .decl d => (∃ x e, declExpr? d = some (x, e) ∧ CS e ∧ LitsQuiet s e ∧ triggers (scanOperands s true [e]) = false) ∨
      (∃ x t, declVar? d = some (x, t) ∧ isIfaceType s t = false) ∨
      (∃ x t e, declTV? d = some (x, t, e) ∧ isIfaceType s t = false ∧ CS e ∧ LitsQuiet s e ∧
        triggers (scanOperands s true [e]) = false)
  | .ret es => ∃ e, es = [e] ∧ CS e ∧ LitsQuiet s e ∧ triggers (scanOperands s true [e]) = false
  | .block ss => NoTrigSs s ss
  | .if_ init c b els => init = none ∧ CS c ∧ LitsQuiet s c ∧ triggers (scanE s false c) = false ∧
      NoTrigSs s b ∧ NoTrigOS s els
  | .assign tok lhs rhs => (tok = ":=" ∨ tok = "=") ∧ lhs.all isIdentE = true ∧ CSs rhs ∧ LitsQuietArgs s rhs ∧
      triggers (scanEs s lhs ++ scanOperands s true rhs) = false
  | .branch _ => True
  | .for_ init c p b => init = none ∧ c = none ∧ p = none ∧ NoTrigSs s b
  | .expr e => CS e ∧ LitsQuiet s e ∧ triggers (scanE s true e) = false
  | .incDec .. | .switch .. | .typeSwitch .. | .range ..
  | .defer_ _ | .empty | .unsupported _ | .localType _ => False
def NoTrigSs (s : Scope) : List Stmt → Prop
  | [] => True
  | st :: ss => NoTrigS s st ∧ NoTrigSs (afterS s st) ss
def NoTrigOS (s : Scope) : Option Stmt → Prop
  | none => True
  | some st => NoTrigS s st
end

mutual
theorem hS_noTrig (s : Scope) : ∀ (st : Stmt), NoTrigS s st → ∀ h, (hS s st).run h = (([st], afterS s st), h)
  | .decl d, hst, h => by
    simp only [NoTrigS] at hst
    rcases hst with ⟨x, le, hd, hc, hq, ht⟩ | ⟨x, te, hd, hi⟩ | ⟨x, te, le, hd, hi, hc, hq, ht⟩
    · have hd' := declExpr?_some hd
      subst hd'
      simp only [hS, hSpecs, blocked_off ht, ht, StateT.run_bind]
      rw [isolated_run _ [le] (hOperands_cc s true le hc hq) h]
      rfl
    · have hd' := declVar?_some hd
      subst hd'
      have hq : LitsQuietArgs s [] := trivial
      have h0 : scanOperands s true [] = [] := by simp [scanOperands, scanSlots]
      have ht : triggers ([] : List Ev) = false := by simp [triggers]
      have hb : blocked ([] : List Ev) = none := by simp [blocked, ht]
      simp only [hS, hSpecs, hi, h0, hb, ht, StateT.run_bind]
      rw [isolated_run _ [] (hOperands_ccs s true [] trivial hq) h]
      simp [afterS, declExpr?, declVar?]
      rfl
    · have hd' := declTV?_some hd
      subst hd'
      simp only [hS, hSpecs, hi, blocked_off ht, ht, StateT.run_bind]
      rw [isolated_run _ [le] (hOperands_cc s true le hc hq) h]
      simp [afterS, declExpr?, declVar?, declTV?]
      rfl
  | .ret es, hst, h => by
    simp only [NoTrigS] at hst
    obtain ⟨le, rfl, hc, hq, ht⟩ := hst
    simp only [hS, blocked_off ht, ht, StateT.run_bind]
    rw [isolated_run _ [le] (hOperands_cc s true le hc hq) h]
    rfl
  | .block ss, hss, h => by
    simp only [NoTrigS] at hss
    simp only [hS, StateT.run_bind, hSs_noTrig s ss hss h]
    rfl
  | .if_ init lc la els, hst, h => by
    simp only [NoTrigS] at hst
    obtain ⟨rfl, hc, hq, ht, hb, he⟩ := hst
    obtain ⟨s', hes⟩ := hOS_noTrig s els he h
    simp only [hS, hOS, StateT.run_bind, StateT.run_pure, idb, id_pure]
    simp only [blocked_off ht, ht, StateT.run_bind, isolated_run _ lc (hE_cs s false lc hc hq), idb,
      hSs_noTrig s la hb h, hes]
    cases els <;> rfl
  | .assign tok lhs rhs, hst, h => by
    simp only [NoTrigS] at hst
    obtain ⟨htok, hl, hc, hq, ht⟩ := hst
    obtain ⟨xs, rfl⟩ := idents_map lhs hl
    have hlc := idents_cc s xs
    -- Names on the left: the right side is the top-level operand for `:=` and `=` alike.
    have hall : (xs.all fun _ => true) = true := List.all_eq_true.2 fun _ _ => rfl
    rw [hS]
    rcases htok with rfl | rfl
    · simp only [show ((":=" : String) == ":=") = true from rfl, Bool.true_or, blocked_off ht, ht, ite_true,
        StateT.run_bind]
      rw [isolated_run _ (xs.map .ident, rhs) (fun h' => by
        simp only [StateT.run_bind, StateT.run_pure, pure_bind, idb, hOperands_ccs s true rhs hc hq h']; rfl) h]
      rfl
    · simp only [show (("=" : String) == ":=") = false from rfl, show (("=" : String) == "=") = true from rfl,
        Bool.and_true, List.all_map, Function.comp_def, hall,
        Bool.or_true, Bool.false_eq_true, ite_false, blocked_off ht, ht, StateT.run_bind]
      rw [isolated_run _ (xs.map .ident, rhs) (fun h' => by
        simp only [StateT.run_bind, StateT.run_pure, hEs_cs s _ hlc.1 hlc.2 h', idb,
          hOperands_ccs s true rhs hc hq h']; rfl) h]
      rfl
  | .branch _, _, h => rfl
  | .for_ init c p b, hst, h => by
    simp only [NoTrigS] at hst
    obtain ⟨rfl, rfl, rfl, hb⟩ := hst
    simp only [hS, hOS, hOE, StateT.run_bind, StateT.run_pure, pure_bind, idb, hSs_noTrig s b hb h]
    simp [scanOE, triggers, afterS]
    rfl
  | .expr e, hst, h => by
    simp only [NoTrigS] at hst
    obtain ⟨hc, hq, ht⟩ := hst
    simp only [hS, blocked_off ht, ht, StateT.run_bind]
    rw [isolated_run _ e (hE_cs s true e hc hq) h]
    rfl
  | .incDec .., h', _ | .switch .., h', _
  | .typeSwitch .., h', _ | .range .., h', _ | .defer_ _, h', _
  | .empty, h', _ | .unsupported _, h', _ | .localType _, h', _ => by simp only [NoTrigS] at h'
theorem hSs_noTrig (s : Scope) : ∀ (ss : List Stmt), NoTrigSs s ss → ∀ h, (hSs s ss).run h = (ss, h)
  | [], _, h => rfl
  | st :: ss, ⟨h1, h2⟩, h => by
    simp only [hSs, StateT.run_bind, hS_noTrig s st h1 h, idb, hSs_noTrig (afterS s st) ss h2 h]
    rfl
theorem hOS_noTrig (s : Scope) : ∀ (els : Option Stmt), NoTrigOS s els → ∀ h,
    ∃ s', (hOS s els).run h = ((els.toList, s'), h)
  | none, _, h => ⟨s, rfl⟩
  | some st, hst, h => ⟨afterS s st, by simp only [hOS, hS_noTrig s st hst h]; rfl⟩
end


/-! ## The events, read without a scope -/

/-- `panic` names Go's builtin there. -/
def isBuiltinPanic : CallKind → Bool
  | .builtin b => b == "panic"
  | _ => false

/-- The events of reading the callee `q.m` of a call: none for a function of the standard
    library (`std.NewImmutable`, the only package lowered code names), and for a method of a
    local `q` (step 4c's `_tmp_1.IsDefined()`, `std`'s `o.isSome()`) the local's read and the
    selection's, which may read state and panic as a field read does (`scanE`'s). -/
def methodRecv (q : String) : List Ev := if q = "std" then [] else [.read false none, .read true (some .nil)]

mutual
/-- **The events of a lowered expression in a scope it fits** (`canon_eq`): reads change
    nothing, `f(args)` is a call node over `f`'s read and its arguments' events, an IIFE a
    call node with nothing read before it (its body is a function of its own), a division
    or modulo by anything but a non-zero literal may panic dividing, a shift by anything but
    a literal may panic shifting. -/
def canon (top : Bool) : Expr → List Ev
  | .ident _ => [.read false none]
  | .paren x => canon top x
  | .unary _ x => canon false x
  | .binary op x y =>
    if op == "&&" || op == "||" then
      [mkNode false [] [mkNode false [] (canon false x), mkNode false [] (canon false y)]]
    else
      canon false x ++ canon false y ++
        (if (op == "/" || op == "%") && !isNonzeroLit y then [.read false (some .div)]
         else if (op == "<<" || op == ">>") && !isLit y then [.read false (some .shift)]
         else [])
  | .call (.ident _) args _ =>
    if top then [.read false none] ++ canonArgs args
    else [mkNode true [.text] ([.read false none] ++ canonArgs args)]
  | .call (.funcLit _ _) args _ =>
    if top then canonArgs args else [mkNode true [.text] (canonArgs args)]
  | .call (.selector (.ident q) _) args _ =>
    let inner := if q = "fmt" then canonFmt args else methodRecv q ++ canonArgs args
    if top then inner else [mkNode true [.text] inner]
  | .call (.selector (.composite _ elts) _) args _ =>
    if top then canonArgs elts ++ canonArgs args else [mkNode true [.text] (canonArgs elts ++ canonArgs args)]
  | .call (.selector y _) args _ =>
    let ef := canon false y ++ [.read true (some .nil)]
    if top then ef ++ canonArgs args else [mkNode true [.text] (ef ++ canonArgs args)]
  | .selector x _ => canon false x ++ [.read true (some .nil)]
  | .composite _ elts => canonArgs elts
  | .keyValue _ v => canon false v
  | _ => []
def canonArgs : List Expr → List Ev
  | [] => []
  | a :: as => canon false a ++ canonArgs as
/-- **The events of a `fmt` call's arguments** (`scanFmtArgs`, step 5a1; step 5b's
    `fmt.Sprintf` too): each converted to `any`; a comparison's or a negation's `bool` is an
    O-node of its own (gc copies it at its place, `addrTemp`, when the statement's rewrite is
    on), any other argument is read as `canon` reads it. -/
def canonFmt : List Expr → List Ev
  | [] => []
  | a :: as => (if isBoolOp a then [mkNode false [] (canon false a)] else canon false a) ++ canonFmt as
end

mutual
/-- **An expression fits a scope**: no name it reads is one a call may change there, each
    name it calls is a call there (not a conversion or builtin) of a function with one
    result, not a variable, and each IIFE has one result and a body that fits the scope the
    rewrite gives it. What gc's model reads then is `canon` (`canon_eq`). -/
def FitsE (s : Scope) : Expr → Prop
  | .ident x => changeableName s x = false
  | .paren x | .unary _ x => FitsE s x
  | .binary _ x y => FitsE s x ∧ FitsE s y
  | .call (.ident f) args _ => callKind s (.ident f) = .call ∧ changeableName s f = false ∧
      singleResult s (.ident f) = true ∧ FitsEs s args
  | .call (.funcLit sig b) args _ => resultCount sig = 1 ∧ FitsSs (litScope s sig) b ∧ FitsEs s args
  | .call (.selector (.ident q) m) args _ => callKind s (.selector (.ident q) m) = .call ∧
      singleResult s (.selector (.ident q) m) = true ∧ isFmtFunc s (.selector (.ident q) m) = (q == "fmt") ∧
      (if q = "std" then isPkgFunc s (.selector (.ident q) m) = true
        else if q = "fmt" then m = "Sprintf" ∧ isPkgFunc s (.selector (.ident q) m) = true
        else s.import? q = none ∧ changeableName s q = false) ∧ FitsEs s args
  | .call (.selector (.composite t elts) m) args _ => callKind s (.selector (.composite t elts) m) = .call ∧
      singleResult s (.selector (.composite t elts) m) = true ∧ isMethodSel s (.selector (.composite t elts) m) = true ∧
      FitsEs s elts ∧ FitsEs s args
  | .call (.selector y m) args _ => callKind s (.selector y m) = .call ∧ singleResult s (.selector y m) = true ∧
      FitsE s y ∧ FitsEs s args
  | .selector (.ident q) _ => s.import? q = none ∧ changeableName s q = false
  | .selector x _ => FitsE s x
  | .composite _ elts => FitsEs s elts
  | .keyValue _ v => FitsE s v
  | _ => True
def FitsEs (s : Scope) : List Expr → Prop
  | [] => True
  | a :: as => FitsE s a ∧ FitsEs s as
/-- **A body fits a scope**: its statements' expressions do (`FitsE`), each in the scope gc's
    rewrite gives it (a declaration's name bound for the statements after it). -/
def FitsS (s : Scope) : Stmt → Prop
  | .decl (.value false [.mk [_] none [e]]) => FitsE s e
  | .decl (.value false [.mk [_] (some t) []]) => isIfaceType s t = false
  | .decl (.value false [.mk [_] (some t) [e]]) => isIfaceType s t = false ∧ FitsE s e
  | .ret es => FitsEs s es
  | .block ss => FitsSs s ss
  | .if_ _ c b els => FitsE s c ∧ FitsSs s b ∧ FitsOS s els
  | .assign _ lhs rhs => FitsEs s lhs ∧ FitsEs s rhs
  | .for_ _ _ _ b => FitsSs s b
  | .expr e => FitsX s e
  | _ => True
def FitsSs (s : Scope) : List Stmt → Prop
  | [] => True
  | st :: ss => FitsS s st ∧ FitsSs (afterS s st) ss
def FitsOS (s : Scope) : Option Stmt → Prop
  | none => True
  | some st => FitsS s st
/-- **A call statement fits a scope**: a call `q.f(args)` of a `fmt` function GoCore models
    (`main`'s `fmt.Println`, step 5a1), of a package the program does not hold, its
    arguments fitting; any other, the builtin `panic` there. -/
def FitsX (s : Scope) : Expr → Prop
  | .call (.selector (.ident q) f) args false => isFmtFunc s (.selector (.ident q) f) = true ∧
      isPkgFunc s (.selector (.ident q) f) = true ∧ callKind s (.selector (.ident q) f) = .call ∧ FitsEs s args
  | _ => isBuiltinPanic (callKind s (.ident "panic")) = true
end

theorem readsChangeable_append (a b : List Ev) :
    readsChangeable (a ++ b) = (readsChangeable a || readsChangeable b) := by
  simp [readsChangeable, List.any_append]

mutual
theorem canon_noRead (top : Bool) : ∀ e, CC e → readsChangeable (canon top e) = false
  | .ident _, _ => rfl
  | .intLit _, _ | .strLit _, _ => rfl
  | .paren x, hc => canon_noRead top x hc
  | .unary _ x, ⟨_, hc⟩ => canon_noRead false x hc
  | .binary op x y, ⟨hx, hy⟩ => by
    simp only [canon]
    split
    · rfl
    · simp only [readsChangeable_append, canon_noRead false x hx, canon_noRead false y hy, Bool.false_or]
      split
      · rfl
      · split <;> rfl
  | .call (.ident _) args false, hc => by
    simp only [canon]
    split
    · simp only [readsChangeable_append, canonArgs_noRead args hc]; rfl
    · rfl
  | .call (.funcLit _ _) [] false, _ => by simp only [canon]; split <;> rfl
  | .charLit _, hc | .floatLit .., hc | .composite .., hc | .keyValue .., hc | .funcLit .., hc
  | .selector .., hc | .index .., hc | .sliceExpr .., hc | .typeAssert .., hc | .star _, hc
  | .structType _, hc | .interfaceType _, hc | .funcType _, hc | .arrayType .., hc | .mapType .., hc
  | .ellipsis, hc | .unsupported _, hc | .call (.ident _) _ true, hc | .call (.funcLit _ _) _ true, hc
  | .call (.funcLit _ _) (_ :: _) false, hc => by simp [CC] at hc
  | .call (.intLit _) _ _, hc | .call (.strLit _) _ _, hc | .call (.charLit _) _ _, hc
  | .call (.floatLit ..) _ _, hc | .call (.composite ..) _ _, hc | .call (.keyValue ..) _ _, hc
  | .call (.paren _) _ _, hc | .call (.selector ..) _ _, hc
  | .call (.index ..) _ _, hc | .call (.sliceExpr ..) _ _, hc | .call (.typeAssert ..) _ _, hc
  | .call (.call ..) _ _, hc | .call (.star _) _ _, hc | .call (.unary ..) _ _, hc | .call (.binary ..) _ _, hc
  | .call (.structType _) _ _, hc | .call (.interfaceType _) _ _, hc | .call (.funcType _) _ _, hc
  | .call (.arrayType ..) _ _, hc | .call (.mapType ..) _ _, hc | .call .ellipsis _ _, hc
  | .call (.unsupported _) _ _, hc => by simp [CC] at hc
theorem canonArgs_noRead : ∀ es, CCs es → readsChangeable (canonArgs es) = false
  | [], _ => rfl
  | a :: as, ⟨ha, has⟩ => by simp only [canonArgs, readsChangeable_append, canon_noRead false a ha, canonArgs_noRead as has]; rfl
end

theorem slotEv_off (s : Scope) (e : Expr) (evs : List Ev) (h : readsChangeable evs = false) : slotEv s e evs = [] := by
  unfold slotEv; split
  · rfl
  · simp [h]

/-- The only argument of a call is no call of unknown arity, when it fits. -/
theorem soleUnknown_fits (s : Scope) (args : List Expr) (hc : CCs args) (hfs : FitsEs s args) :
    soleUnknown s args = false := by
  unfold soleUnknown
  split
  · rename_i a
    have hfa := hfs.1
    have hca := (show CCs [a] from hc).1
    unfold unknownArity
    split
    · rename_i fn as sp
      cases fn
      case ident g =>
        simp only [FitsE] at hfa
        simp [hfa.1, hfa.2.2.1]
      case funcLit sig b =>
        simp only [FitsE] at hfa
        simp [callKind_funcLit, singleResult, hfa.1]
      all_goals simp [CC] at hca
    · rfl
  · rfl

mutual
/-- **The bridge**: in a scope a lowered expression fits, gc's model reads `canon`. -/
theorem canon_eq (s : Scope) (top : Bool) : ∀ (e : Expr), CC e → FitsE s e → scanE s top e = canon top e
  | .ident x, _, hf => by simp only [FitsE] at hf; simp [scanE, canon, hf]
  | .intLit _, _, _ | .strLit _, _, _ => by simp [scanE, canon]
  | .paren x, hc, hf => by simp only [scanE, canon]; exact canon_eq s top x hc hf
  | .unary op x, ⟨hop, hc⟩, hf => by
    have : (op == "<-") = false := by
      simp only [List.mem_cons, List.not_mem_nil, or_false] at hop
      rcases hop with rfl | rfl | rfl | rfl <;> rfl
    simp only [scanE, canon, this, Bool.false_eq_true, ite_false]
    exact canon_eq s false x hc hf
  | .binary op x y, ⟨hx, hy⟩, ⟨fx, fy⟩ => by
    simp only [scanE, canon, canon_eq s false x hx fx, canon_eq s false y hy fy]
    split
    · rfl
    · simp only [slotEv_off s x _ (canon_noRead false x hx), slotEv_off s y _ (canon_noRead false y hy)]
      simp
  | .call (.ident f) args false, hc, ⟨hk, hch, hsr, hfs⟩ => by
    simp only [scanE, hk, isPkgFunc, Bool.false_eq_true, ite_false, isMethodSel, soleUnknown_fits s args hc hfs,
      isFmtFunc]
    simp only [hch, canon]
    rw [scanArgs_eq s _ args hc hfs]
  | .call (.funcLit sig b) [] false, _, _ => by
    simp [scanE, callKind_funcLit, isPkgFunc, isMethodSel, soleUnknown, isFmtFunc, scanArgs, canon, canonArgs]
theorem scanArgs_eq (s : Scope) (conv : List Bool) : ∀ (es : List Expr), CCs es → FitsEs s es →
    scanArgs s conv es = canonArgs es
  | [], _, _ => by simp [scanArgs, canonArgs]
  | e :: es, ⟨he, hes⟩, ⟨fe, fes⟩ => by
    simp only [scanArgs, canonArgs, canon_eq s false e he fe, slotEv_off s e _ (canon_noRead false e he),
      scanArgs_eq s conv.tail es hes fes]
    split <;> simp
end


/-- `canon` of a statement's operand list (`scanOperands`): an only operand is the top-level one. -/
def canonOps (top : Bool) : List Expr → List Ev
  | [e] => canon top e
  | es => canonArgs es

/-! ## The events of step 4a's shapes, slots dropped

A field read is read late and may panic on a nil pointer for all Hoist knows (it has no
types), so it counts as reading changeable state, and a value reading one, in a place that
may convert it to an interface, gives a slot (`slotEv`). Slots never fire the trigger
(`triggers_noSlots`), so the bridge for `CS` is `canon` up to slots (`canonS_eq`); for
step 3's shapes there are none, and `canon_eq` is exact. -/

theorem noSlots_ite_slotEv (c : Bool) (s : Scope) (e : Expr) (evs : List Ev) :
    noSlots (if c = true then slotEv s e evs else []) = [] := by
  split
  · exact noSlots_slotEv s e evs
  · simp [noSlots]

/-- The only argument of a call is no call of unknown arity, when it fits (`CS`). -/
theorem soleUnknown_fitsS (s : Scope) (args : List Expr) (hc : CSs args) (hfs : FitsEs s args) :
    soleUnknown s args = false := by
  unfold soleUnknown
  split
  · rename_i a
    have hfa := hfs.1
    have hca := (show CSs [a] from hc).1
    unfold unknownArity
    split
    · rename_i fn as sp
      cases fn
      case ident g =>
        simp only [FitsE] at hfa
        simp [hfa.1, hfa.2.2.1]
      case funcLit sig b =>
        simp only [FitsE] at hfa
        simp [callKind_funcLit, singleResult, hfa.1]
      case selector y m =>
        cases y
        all_goals (simp only [FitsE] at hfa; simp [hfa.1, hfa.2.1])
      all_goals simp [CS] at hca
    · rfl
  · rfl

mutual
/-- **The bridge for step 4a's shapes**: in a scope a `CS` expression fits, gc's model
    reads `canon`, its slots dropped. -/
theorem canonS_eq (s : Scope) (top : Bool) : ∀ (e : Expr), CS e → FitsE s e →
    noSlots (scanE s top e) = canon top e
  | .ident x, _, hf => by simp only [FitsE] at hf; simp [scanE, canon, hf, noSlots]
  | .intLit _, _, _ | .strLit _, _, _ => by simp [scanE, canon, noSlots]
  | .paren x, hc, hf => by simp only [scanE, canon]; exact canonS_eq s top x hc hf
  | .unary op x, ⟨hop, hc⟩, hf => by
    have : (op == "<-") = false := by
      simp only [List.mem_cons, List.not_mem_nil, or_false] at hop
      rcases hop with rfl | rfl | rfl | rfl <;> rfl
    simp only [scanE, canon, this, Bool.false_eq_true, ite_false]
    exact canonS_eq s false x hc hf
  | .binary op x y, ⟨hx, hy⟩, ⟨fx, fy⟩ => by
    have ihx := canonS_eq s false x hx fx
    have ihy := canonS_eq s false y hy fy
    simp only [scanE, canon]
    split
    · simp only [noSlots_mkNode, ihx, ihy]; simp [noSlots]
    · simp only [noSlots_append, ihx, ihy, noSlots_ite_slotEv, List.append_nil]
      split
      · simp [noSlots]
      · split <;> simp [noSlots]
  | .call (.ident f) args false, hc, ⟨hk, hch, hsr, hfs⟩ => by
    have ha := scanArgsS_eq s (argConv s (.ident f) args.length) args hc hfs
    simp only [scanE, hk, isPkgFunc, Bool.false_eq_true, ite_false, isMethodSel, soleUnknown_fitsS s args hc hfs,
      isFmtFunc, hch]
    cases top <;> simp [canon, noSlots_mkNode, ha, noSlots]
  | .call (.funcLit sig b) [] false, _, _ => by
    cases top <;> simp [scanE, callKind_funcLit, isPkgFunc, isMethodSel, soleUnknown, isFmtFunc, scanArgs,
      canon, canonArgs, noSlots, mkNode, innerEffect, innerPanics]
  | .call (.selector (.ident q) m) args false, hc, hf => by
    simp only [FitsE] at hf
    obtain ⟨hk, -, hfmt, hpk, hfs⟩ := hf
    have ha := scanArgsS_eq s (argConv s (.selector (.ident q) m) args.length) args hc hfs
    by_cases hq : q = "std"
    · simp only [hq, ite_true] at hpk
      subst hq
      have hfmt' : isFmtFunc s (.selector (.ident "std") m) = false := by simpa using hfmt
      simp only [scanE, hk, hpk, ite_true, soleUnknown_fitsS s args hc hfs, hfmt', Bool.false_eq_true, ite_false,
        List.nil_append]
      cases top <;> simp [canon, methodRecv, noSlots_mkNode, ha, noSlots]
    · by_cases hqf : q = "fmt"
      · subst hqf
        have hpk' : isPkgFunc s (.selector (.ident "fmt") m) = true := by simpa using hpk.2
        have hfmt' : isFmtFunc s (.selector (.ident "fmt") m) = true := by simpa using hfmt
        have hf2 := scanFmtArgs_eq s args hc hfs
        simp only [scanE, hk, hpk', ite_true, soleUnknown_fitsS s args hc hfs, hfmt', Bool.false_eq_true, ite_false,
          List.nil_append]
        cases top <;> simp [canon, noSlots_mkNode, hf2, noSlots]
      · simp only [hq, hqf, ite_false] at hpk
        obtain ⟨himp, hch⟩ := hpk
        have hfmt' : isFmtFunc s (.selector (.ident q) m) = false := by rw [hfmt]; exact beq_false_of_ne hqf
        have hnp : isPkgFunc s (.selector (.ident q) m) = false := by simp [isPkgFunc, himp]
        simp only [scanE, hk, hnp, Bool.false_eq_true, ite_false, isMethodSel, soleUnknown_fitsS s args hc hfs, hfmt',
          himp, hch]
        cases top <;> simp [canon, methodRecv, hq, hqf, noSlots_mkNode, ha, noSlots]
  | .call (.selector (.composite t elts) m) args false, ⟨hy, hca⟩, hf => by
    simp only [FitsE] at hf
    obtain ⟨hk, -, hms, hfy, hfs⟩ := hf
    have ihy := canonS_eq s false (.composite t elts) hy hfy
    have ha := scanArgsS_eq s (argConv s (.selector (.composite t elts) m) args.length) args hca hfs
    simp only [canon, scanE] at ihy
    simp only [scanE, hk, isPkgFunc, hms, ite_true, Bool.false_eq_true, ite_false,
      soleUnknown_fitsS s args hca hfs, isFmtFunc]
    rw [List.dropLast_concat]
    cases top <;> simp [canon, noSlots_mkNode, noSlots_append, ha, ihy, noSlots]
  | .call (.selector (.selector x F) m) args false, ⟨hy, hca⟩, hf => by
    simp only [FitsE] at hf
    obtain ⟨hk, -, hfy, hfs⟩ := hf
    have ihy := canonS_eq s false (.selector x F) hy hfy
    have ha := scanArgsS_eq s (argConv s (.selector (.selector x F) m) args.length) args hca hfs
    simp only [scanE, hk, isPkgFunc, isMethodSel, Bool.false_eq_true, ite_false, soleUnknown_fitsS s args hca hfs,
      isFmtFunc] at ihy ⊢
    cases top <;> simp [canon, noSlots_mkNode, noSlots_append, ha, ihy, noSlots]
  | .selector x F, ⟨hc, hsel⟩, hf => by
    have ih := canonS_eq s false x hc
    cases x
    case ident q =>
      simp only [FitsE] at hf
      simp [scanE, hf.1, hf.2, canon, noSlots]
    case call fn as d =>
      show noSlots (scanE s false (.call fn as d) ++ [.read true (some .nil)]) = canon false (.call fn as d) ++ _
      rw [noSlots_append, ih hf]; simp [noSlots]
    case composite t es =>
      show noSlots (scanE s false (.composite t es) ++ [.read true (some .nil)]) = canon false (.composite t es) ++ _
      rw [noSlots_append, ih hf]; simp [noSlots]
    all_goals simp [selT] at hsel
  | .composite t elts, hc, hf => by
    simp only [scanE, canon]
    exact scanElemsS_eq s _ 0 elts hc hf
  | .keyValue (.ident k) v, hc, hf => by
    simp only [scanE, canon, List.nil_append]
    exact canonS_eq s false v hc hf
theorem scanArgsS_eq (s : Scope) (conv : List Bool) : ∀ (es : List Expr), CSs es → FitsEs s es →
    noSlots (scanArgs s conv es) = canonArgs es
  | [], _, _ => by simp [scanArgs, canonArgs, noSlots]
  | e :: es, ⟨he, hes⟩, ⟨fe, fes⟩ => by
    simp only [scanArgs, canonArgs, noSlots_append, canonS_eq s false e he fe, noSlots_ite_slotEv,
      scanArgsS_eq s conv.tail es hes fes, List.append_nil]
/-- **The bridge for a `fmt` call's arguments** (step 5a1; 5b's `fmt.Sprintf`): in a scope they fit, gc's model
    reads `canonFmt`, slots dropped. -/
theorem scanFmtArgs_eq (s : Scope) : ∀ (es : List Expr), CSs es → FitsEs s es →
    noSlots (scanFmtArgs s es) = canonFmt es
  | [], _, _ => by simp [scanFmtArgs, canonFmt, noSlots]
  | e :: es, ⟨he, hes⟩, ⟨fe, fes⟩ => by
    simp only [scanFmtArgs, canonFmt, noSlots_append, scanFmtArgs_eq s es hes fes]
    split
    · rw [noSlots_mkNode, canonS_eq s false e he fe]; simp [noSlots]
    · simp only [noSlots_append, canonS_eq s false e he fe, noSlots_slotEv, List.append_nil]
theorem scanElemsS_eq (s : Scope) (conv : Nat → String → Bool) (i : Nat) : ∀ (es : List Expr), CSs es →
    FitsEs s es → noSlots (scanElems s conv i es) = canonArgs es
  | [], _, _ => by simp [scanElems, canonArgs, noSlots]
  | e :: es, ⟨he, hes⟩, ⟨fe, fes⟩ => by
    simp only [scanElems, canonArgs, noSlots_append, canonS_eq s false e he fe, noSlots_ite_slotEv,
      scanElemsS_eq s conv (i + 1) es hes fes, List.append_nil]
end

theorem scanEs_eq (s : Scope) : ∀ (es : List Expr), CSs es → FitsEs s es → noSlots (scanEs s es) = canonArgs es
  | [], _, _ => by simp [scanEs, canonArgs, noSlots]
  | e :: es, ⟨he, hes⟩, ⟨fe, fes⟩ => by
    simp only [scanEs, canonArgs, noSlots_append, canonS_eq s false e he fe, scanEs_eq s es hes fes]

theorem scanSlots_eq (s : Scope) : ∀ (es : List Expr), CSs es → FitsEs s es → noSlots (scanSlots s es) = canonArgs es
  | [], _, _ => by simp [scanSlots, canonArgs, noSlots]
  | e :: es, ⟨he, hes⟩, ⟨fe, fes⟩ => by
    simp only [scanSlots, canonArgs, noSlots_append, canonS_eq s false e he fe, noSlots_slotEv,
      scanSlots_eq s es hes fes, List.append_nil]

theorem scanOperands_eq (s : Scope) (top : Bool) (es : List Expr) (hc : CSs es) (hf : FitsEs s es) :
    noSlots (scanOperands s top es) = canonOps top es := by
  match es, hc, hf with
  | [e], hc, hf => simp only [scanOperands, canonOps]; exact canonS_eq s top e hc.1 hf.1
  | [], _, _ => simp [scanOperands, scanSlots, canonOps, canonArgs, noSlots]
  | a :: b :: es, hc, hf => simp only [scanOperands, canonOps]; exact scanSlots_eq s _ hc hf


/-- A statement `q.f(args)` of a `fmt` function, fitting: gc's model reads `canonFmt` of its
    arguments, nothing for the function (a package's, not a variable). -/
theorem scanE_fmt (s : Scope) (q f : String) (args : List Expr) (hc : CSs args)
    (hf : FitsX s (.call (.selector (.ident q) f) args false)) :
    noSlots (scanE s true (.call (.selector (.ident q) f) args false)) = canonFmt args := by
  obtain ⟨hfm, hpk, hk, hfs⟩ := hf
  simp only [scanE, hk, hpk, ite_true, soleUnknown_fitsS s args hc hfs, hfm, Bool.false_eq_true, ite_false,
    List.nil_append]
  exact scanFmtArgs_eq s args hc hfs

/-! ## The orders step 3a allows -/

mutual
/-- `CC`, as a check, with each IIFE's body a `Body3` body. -/
def ccB : Expr → Bool
  | .ident _ | .intLit _ | .strLit _ => true
  | .paren x => ccB x
  | .unary op x => decide (op ∈ ["-", "+", "^", "!"]) && ccB x
  | .binary _ x y => ccB x && ccB y
  | .call (.ident _) args false => ccBs args
  | .call (.funcLit _ b) [] false => body3Ss b
  | .call (.selector (.ident _) _) args false => ccBs args
  | .call (.selector (.composite _ elts) _) args false => ccBs elts && ccBs args
  | .call (.selector (.selector x _) _) args false => (ccB x && selT x) && ccBs args
  | .selector x _ => ccB x && selT x
  | .composite _ elts => ccBs elts
  | .keyValue (.ident _) v => ccB v
  | _ => false
def ccBs : List Expr → Bool
  | [] => true
  | a :: as => ccB a && ccBs as
/-- **No statement fires gc's trigger** on `canon`'s events: decidable. -/
def body3S : Stmt → Bool
  | .decl (.value false [.mk [_] none [e]]) => ccB e && !triggers (canon true e)
  | .decl (.value false [.mk [_] (some _) []]) => true
  | .decl (.value false [.mk [_] (some _) [e]]) => ccB e && !triggers (canon true e)
  | .ret [e] => ccB e && !triggers (canon true e)
  | .block ss => body3Ss ss
  | .if_ init c b els => init.isNone && (ccB c && !triggers (canon false c)) && body3Ss b && body3OS els
  | .assign tok lhs rhs => (tok == ":=" || tok == "=") && lhs.all isIdentE && ccBs rhs &&
      !triggers (canonArgs lhs ++ canonOps true rhs)
  | .branch b => b == "continue"
  | .for_ init c p b => init.isNone && c.isNone && p.isNone && body3Ss b
  | .expr (.call (.ident "panic") [.strLit _] false) => true
  | .expr (.call (.selector (.ident "fmt") "Println") args false) => ccBs args && !triggers (canonFmt args)
  | _ => false
def body3Ss : List Stmt → Bool
  | [] => true
  | st :: ss => body3S st && body3Ss ss
def body3OS : Option Stmt → Bool
  | none => true
  | some st => body3S st
end

mutual
theorem ccB_sound : ∀ (e : Expr), ccB e = true → CS e
  | .ident _, _ | .intLit _, _ | .strLit _, _ => trivial
  | .paren x, h => ccB_sound x h
  | .unary op x, h => by
    simp only [ccB, Bool.and_eq_true, decide_eq_true_eq] at h
    exact ⟨h.1, ccB_sound x h.2⟩
  | .binary _ x y, h => by
    simp only [ccB, Bool.and_eq_true] at h
    exact ⟨ccB_sound x h.1, ccB_sound y h.2⟩
  | .call fn args sp, h => by
    have ha := ccBs_sound args
    cases sp
    · cases fn
      case ident => exact ha h
      case funcLit sig b => cases args <;> first | trivial | simp [ccB] at h
      case selector y m =>
        cases y
        case ident => exact ha h
        case selector x F =>
          simp only [ccB, Bool.and_eq_true] at h
          exact ⟨⟨ccB_sound x h.1.1, h.1.2⟩, ha h.2⟩
        case composite t elts =>
          simp only [ccB, Bool.and_eq_true] at h
          exact ⟨ccBs_sound elts h.1, ha h.2⟩
        all_goals simp [ccB] at h
      all_goals simp [ccB] at h
    · cases fn
      case funcLit => cases args <;> simp [ccB] at h
      case selector y m => cases y <;> simp [ccB] at h
      all_goals simp [ccB] at h
  | .selector x _, h => by
    simp only [ccB, Bool.and_eq_true] at h
    exact ⟨ccB_sound x h.1, h.2⟩
  | .composite t elts, h => by
    exact ccBs_sound elts h
  | .keyValue k v, h => by
    have hv := ccB_sound v
    cases k <;> first | exact hv h | simp [ccB] at h
  | .charLit _, h | .floatLit .., h | .funcLit .., h
  | .index .., h | .sliceExpr .., h | .typeAssert .., h | .star _, h
  | .structType _, h | .interfaceType _, h | .funcType _, h | .arrayType .., h | .mapType .., h
  | .ellipsis, h | .unsupported _, h => by simp [ccB] at h
theorem ccBs_sound : ∀ (es : List Expr), ccBs es = true → CSs es
  | [], _ => trivial
  | a :: as, h => by
    simp only [ccBs, Bool.and_eq_true] at h
    exact ⟨ccB_sound a h.1, ccBs_sound as h.2⟩
end

/-- **A body step 3a's order result speaks of**: no statement in which an operand that may
    panic (`/` or `%` by a non-literal, a shift by a non-literal count) precedes a call in
    the same operand list, a call's arguments being a list of their own, and the same in
    each IIFE's body. -/
abbrev Body3 (body : List Stmt) : Prop := body3Ss body = true

/-- A `Body3` operand in a scope it fits: a lowered shape whose events (`canon_eq`) fire no trigger. -/
theorem body3E_spec {s : Scope} {top : Bool} {e : Expr} (h : ccB e && !triggers (canon top e) = true)
    (hf : FitsE s e) : ccB e = true ∧ CS e ∧ triggers (scanE s top e) = false := by
  simp only [Bool.and_eq_true, Bool.not_eq_true'] at h
  have hc := ccB_sound e h.1
  exact ⟨h.1, hc, by rw [← triggers_noSlots, canonS_eq s top e hc hf]; exact h.2⟩

theorem body3S_decl_shape {d : Decl} (h : body3S (.decl d) = true) :
    (∃ x e, d = .value false [.mk [x] none [e]] ∧ (ccB e && !triggers (canon true e)) = true) ∨
      (∃ x t, d = .value false [.mk [x] (some t) []]) ∨
      ∃ x t e, d = .value false [.mk [x] (some t) [e]] ∧ (ccB e && !triggers (canon true e)) = true := by
  rw [body3S.eq_def] at h
  split at h
  · rename_i x e heq
    cases heq
    exact .inl ⟨x, e, rfl, h⟩
  · rename_i x t heq
    cases heq
    exact .inr (.inl ⟨x, t, rfl⟩)
  · rename_i x t e heq
    cases heq
    exact .inr (.inr ⟨x, t, e, rfl, h⟩)
  all_goals first | (rename_i heq; cases heq; done) | cases h

theorem body3S_ret_shape {es : List Expr} (h : body3S (.ret es) = true) :
    ∃ e, es = [e] ∧ (ccB e && !triggers (canon true e)) = true := by
  match es, h with
  | [e], h => exact ⟨e, rfl, h⟩
  | [], h => cases h
  | _ :: _ :: _, h => cases h

/-- A `Body3` call statement: `fmt.Println(args)` or `panic("..")`. -/
theorem body3S_expr_shape {e : Expr} (h : body3S (.expr e) = true) :
    (∃ args, e = .call (.selector (.ident "fmt") "Println") args false ∧
      (ccBs args && !triggers (canonFmt args)) = true) ∨ ∃ m, e = .call (.ident "panic") [.strLit m] false := by
  rw [body3S.eq_def] at h
  split at h
  all_goals first
    | (rename_i m heq; injection heq with heq; exact .inr ⟨m, heq⟩)
    | (rename_i args heq; injection heq with heq; exact .inl ⟨args, heq, h⟩)
    | (rename_i heq; cases heq; done)
    | cases h

mutual
/-- **In a scope it fits, a `Body3` expression's IIFEs are left as they are**. -/
theorem litsQuiet_of (s : Scope) : ∀ (e : Expr), ccB e = true → FitsE s e → LitsQuiet s e
  | .ident _, _, _ | .intLit _, _, _ | .strLit _, _, _ => trivial
  | .paren x, hb, hf => litsQuiet_of s x hb hf
  | .unary _ x, hb, hf => by
    simp only [ccB, Bool.and_eq_true] at hb
    exact litsQuiet_of s x hb.2 hf
  | .binary _ x y, hb, hf => by
    simp only [ccB, Bool.and_eq_true] at hb
    exact ⟨litsQuiet_of s x hb.1 hf.1, litsQuiet_of s y hb.2 hf.2⟩
  | .call fn args sp, hb, hf => by
    have ha := litsQuietArgs_of s args
    cases sp
    · cases fn
      case ident => exact ha hb hf.2.2.2
      case funcLit sig b =>
        cases args
        · exact fun h => hSs_noTrig _ b (noTrigSs_of (litScope s sig) b hb hf.2.1) h
        · simp [ccB] at hb
      case selector y m =>
        cases y
        case ident => exact ⟨trivial, ha hb hf.2.2.2.2⟩
        case selector x F =>
          simp only [ccB, Bool.and_eq_true] at hb
          simp only [FitsE] at hf
          have hx := litsQuiet_of s x hb.1.1
          refine ⟨?_, ha hb.2 hf.2.2.2⟩
          cases x
          case ident => trivial
          all_goals first | exact hx hf.2.2.1 | simp [selT] at hb
        case composite t elts =>
          simp only [ccB, Bool.and_eq_true] at hb
          simp only [FitsE] at hf
          exact ⟨litsQuietArgs_of s elts hb.1 hf.2.2.2.1, ha hb.2 hf.2.2.2.2⟩
        all_goals simp [ccB] at hb
      all_goals simp [ccB] at hb
    · cases fn
      case funcLit => cases args <;> simp [ccB] at hb
      case selector y m => cases y <;> simp [ccB] at hb
      all_goals simp [ccB] at hb
  | .selector x F, hb, hf => by
    simp only [ccB, Bool.and_eq_true] at hb
    have hx := litsQuiet_of s x hb.1
    cases x
    case ident => trivial
    all_goals first | (simp only [FitsE] at hf; exact hx hf) | simp [selT] at hb
  | .composite t elts, hb, hf => by
    exact litsQuietArgs_of s elts hb hf
  | .keyValue k v, hb, hf => by
    have hv := litsQuiet_of s v
    cases k <;> first | exact hv hb hf | simp [ccB] at hb
  | .charLit _, hb, _ | .floatLit .., hb, _ | .funcLit .., hb, _
  | .index .., hb, _ | .sliceExpr .., hb, _ | .typeAssert .., hb, _ | .star _, hb, _
  | .structType _, hb, _ | .interfaceType _, hb, _ | .funcType _, hb, _ | .arrayType .., hb, _ | .mapType .., hb, _
  | .ellipsis, hb, _ | .unsupported _, hb, _ => by simp [ccB] at hb
theorem litsQuietArgs_of (s : Scope) : ∀ (es : List Expr), ccBs es = true → FitsEs s es → LitsQuietArgs s es
  | [], _, _ => trivial
  | a :: as, hb, hf => by
    simp only [ccBs, Bool.and_eq_true] at hb
    exact ⟨litsQuiet_of s a hb.1 hf.1, litsQuietArgs_of s as hb.2 hf.2⟩
/-- **In a scope it fits, a `Body3` statement fires no trigger** (`canon_eq`). -/
theorem noTrigS_of (s : Scope) : ∀ (st : Stmt), body3S st = true → FitsS s st → NoTrigS s st
  | .decl d, hb, hf => by
    rcases body3S_decl_shape hb with ⟨x, e, rfl, hb'⟩ | ⟨x, t, rfl⟩ | ⟨x, t, e, rfl, hb'⟩
    · simp only [FitsS] at hf
      obtain ⟨hcb, hc, ht⟩ := body3E_spec hb' hf
      exact .inl ⟨x, e, rfl, hc, litsQuiet_of s e hcb hf, by simpa [scanOperands] using ht⟩
    · simp only [FitsS] at hf
      exact .inr (.inl ⟨x, t, rfl, hf⟩)
    · simp only [FitsS] at hf
      obtain ⟨hcb, hc, ht⟩ := body3E_spec hb' hf.2
      exact .inr (.inr ⟨x, t, e, rfl, hf.1, hc, litsQuiet_of s e hcb hf.2, by simpa [scanOperands] using ht⟩)
  | .ret [e], hb, hf => by
    simp only [body3S] at hb
    obtain ⟨hcb, hc, ht⟩ := body3E_spec hb hf.1
    exact ⟨e, rfl, hc, litsQuiet_of s e hcb hf.1, by simpa [scanOperands] using ht⟩
  | .block ss, hb, hf => noTrigSs_of s ss hb hf
  | .if_ init c b els, hb, hf => by
    simp only [body3S, Bool.and_eq_true, Option.isNone_iff_eq_none] at hb
    obtain ⟨⟨⟨hi, hcb⟩, hbb⟩, heb⟩ := hb
    obtain ⟨hfc, hfb, hfe⟩ := hf
    obtain ⟨hcb', hc, ht⟩ := body3E_spec (by simpa using hcb) hfc
    exact ⟨hi, hc, litsQuiet_of s c hcb' hfc, ht, noTrigSs_of s b hbb hfb, noTrigOS_of s els heb hfe⟩
  | .ret [], hb, _ | .ret (_ :: _ :: _), hb, _ => by obtain ⟨_, hd, -⟩ := body3S_ret_shape hb; cases hd
  | .assign tok lhs rhs, hb, hf => by
    simp only [body3S, Bool.and_eq_true, Bool.not_eq_true', Bool.or_eq_true, beq_iff_eq] at hb
    obtain ⟨⟨⟨htok, hl⟩, hrb⟩, ht⟩ := hb
    obtain ⟨xs, rfl⟩ := idents_map lhs hl
    have hrc := ccBs_sound rhs hrb
    refine ⟨htok, hl, hrc, litsQuietArgs_of s rhs hrb hf.2, ?_⟩
    rw [← triggers_noSlots, noSlots_append, scanEs_eq s _ (idents_cc s xs).1 hf.1, scanOperands_eq s true rhs hrc hf.2]
    exact ht
  | .branch _, _, _ => trivial
  | .for_ init c p b, hb, hf => by
    simp only [body3S, Bool.and_eq_true, Option.isNone_iff_eq_none] at hb
    obtain ⟨⟨⟨hi, hc⟩, hp⟩, hbb⟩ := hb
    exact ⟨hi, hc, hp, noTrigSs_of s b hbb hf⟩
  | .expr e, hb, hf => by
    rcases body3S_expr_shape hb with ⟨args, rfl, hb'⟩ | ⟨m, rfl⟩
    · simp only [FitsS] at hf
      simp only [Bool.and_eq_true, Bool.not_eq_true'] at hb'
      have hc := ccBs_sound args hb'.1
      refine ⟨hc, ⟨trivial, litsQuietArgs_of s args hb'.1 hf.2.2.2⟩, ?_⟩
      rw [← triggers_noSlots, scanE_fmt s _ _ args hc hf]
      exact hb'.2
    simp only [FitsS, FitsX, isBuiltinPanic] at hf
    refine ⟨by simp [CS, CSs], by simp [LitsQuiet, LitsQuietArgs], ?_⟩
    cases hk : callKind s (.ident "panic") with
    | builtin b =>
      rw [hk] at hf
      simp only [beq_iff_eq] at hf
      subst hf
      simp [scanE, hk, scanSlots, slotEv, readsChangeable, triggers]
    | _ => rw [hk] at hf; cases hf
  | .incDec .., hb, _ | .switch .., hb, _
  | .typeSwitch .., hb, _ | .range .., hb, _ | .defer_ _, hb, _
  | .empty, hb, _ | .unsupported _, hb, _ | .localType _, hb, _ => by simp [body3S] at hb
theorem noTrigSs_of (s : Scope) : ∀ (ss : List Stmt), body3Ss ss = true → FitsSs s ss → NoTrigSs s ss
  | [], _, _ => trivial
  | st :: ss, hb, ⟨h1, h2⟩ => by
    simp only [body3Ss, Bool.and_eq_true] at hb
    exact ⟨noTrigS_of s st hb.1 h1, noTrigSs_of (afterS s st) ss hb.2 h2⟩
theorem noTrigOS_of (s : Scope) : ∀ (els : Option Stmt), body3OS els = true → FitsOS s els → NoTrigOS s els
  | none, _, _ => trivial
  | some st, hb, hf => noTrigS_of s st hb hf
end

/-- The scope gc's rewrite gives function `body` of package `pkg`, file `fi` of `p`: `Hoist.funcScope`,
    as `Hoist.hDecl` builds it over the program's tables. -/
abbrev gcScope (p : Program) (pkg : String) (fi : Nat) (recv : Option Field) (tps : List Field) (sig : Sig)
    (body : List Stmt) : Scope :=
  let c := buildCtx p
  funcScope c (structFields c) (allMethods c) pkg fi recv tps sig body

/-- **An order step 3a's bodies run as written in**: every `Body3` function body that fits
    the scope gc's rewrite gives it is in its place unchanged. That the lowered programs'
    bodies fit is owed by step 3d (from `FunRel` and `buildCtx`). -/
def RunsAsWritten3 (ord : Order) : Prop :=
  ∀ p pi fi i pk name recv tps sig body, p.packages[pi]? = some pk → Body3 body →
    FitsSs (gcScope p pk.path fi recv tps sig body) body →
    declAt p pi fi i = some (.func name recv tps sig (some body)) →
    declAt (ord p) pi fi i = some (.func name recv tps sig (some body))

/-- Left to right, GoCore's evaluator as it is, is such an order. -/
theorem leftToRight_runs3 : RunsAsWritten3 Order.leftToRight :=
  fun _ _ _ _ _ _ _ _ _ _ _ _ _ h => h

/-- **GoCore's model of gc 1.25.5's order runs such bodies as written**: in the scope it
    gives a fitting `Body3` body, no statement fires the trigger (`noTrigSs_of`), and the
    rewrite leaves each as it is (`hSs_noTrig`). -/
theorem gc_runs3 : RunsAsWritten3 Order.gc := by
  intro p pi fi i pk0 name recv tps sig body hpk0 hb hfit hd
  simp only [declAt, Option.bind_eq_bind, Option.bind_eq_some_iff] at hd
  obtain ⟨pk, hpk, f, hf, hdi⟩ := hd
  rw [hpk0] at hpk
  cases hpk
  simp only [Order.gc, gcOrder, declAt, Option.bind_eq_bind, Option.bind_eq_some_iff,
    StateT.run']
  refine Exists.imp (fun a ⟨h1, h2⟩ => ⟨h1, h2⟩) (mapM_getElem (σ := HState) _ _ p.packages {} pi pk0 hpk0 ?_)
  intro h'
  simp only [StateT.run_bind, StateT.run_pure, idbp]
  refine Exists.imp (fun a ⟨h1, h2⟩ => ⟨h1, h2⟩)
    (mapM_getElem (σ := HState) _ _ pk0.files.zipIdx h' fi (f, fi) (by simp [List.getElem?_zipIdx, hf]) ?_)
  intro h''
  simp only [StateT.run_bind, StateT.run_pure, idbp]
  obtain ⟨d', hd', hP⟩ := mapM_getElem
    (hDecl (buildCtx p) (structFields (buildCtx p)) (allMethods (buildCtx p)) pk0.path fi)
    (· = Decl.func name recv tps sig (some body)) f.decls h'' i _ hdi (by
      intro h3
      simp only [hDecl, StateT.run_bind, StateT.run_pure]
      have hid := hSs_noTrig _ body (noTrigSs_of _ body hb hfit) h3
      rw [hid]
      rfl)
  subst hP
  exact hd'

end Gala.M5
