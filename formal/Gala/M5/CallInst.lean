/-
  # M5, step 3a: the hypotheses can be met

  `calls_correct` and the order result `gc_runs3` on concrete programs: `inc(x) = x + 1`
  called as `inc(5)`, every hypothesis discharged, and galaspec's run computed to end with
  `6`, so the theorem's conclusion speaks of a run that ends.
-/
import Gala.M5.CallOrder
import Gala.M5.Loop
import Gala.M5.Prog

namespace Gala.M5

open Gala.GoCore.Full
open Std (HashMap)

/-! ## `inc(5)` -/

def incF : Spec.Func :=
  { name := "inc", params := [⟨"x", some (.name "int")⟩], defaults := [none], result := some (.name "int"),
    body := .binary "+" (.name "x") (.lit (.int 1)) }

def incDs : Spec.Decls := { funcs := [("inc", incF)], structs := [], shorthands := [], sealeds := [], unsupported := [] }

def incSg : Sigs := Sigs.ofFn (fun f => if f = "inc" then some ([.int], .int) else none) (progAr incDs)

def incBody : List Stmt := [.ret [.binary "+" (.ident "x") (.intLit 1)]]

theorem inc_lowerBody : lowerBody 11 incSg incF = some incBody := rfl

def incPkg : PkgCtx :=
  ⟨"main", "main", #[[]], (∅ : HashMap String Obj).insert "inc" (.func 0 [] (lowerSigOf [("x", .int)] .int) (some incBody)),
    {}, #[], #[], {}, false⟩

def incCtx : Ctx := ⟨(∅ : HashMap String PkgCtx).insert "main" incPkg, "main"⟩

def incFs : List (String × Sig × List Stmt) := [("inc", lowerSigOf [("x", .int)] .int, incBody)]

theorem inc_buildCtx : buildCtx (progOf [] [] incFs) = incCtx := by
  simp [buildCtx, progOf, mainPkg, mainDecls, usesStd, incFs, incCtx, incPkg, buildPkg, funDecl, Std.HashMap.fold_eq_foldl_toList]

theorem inc_progSigs : progSigs incDs = incSg := by
  refine progSigs_ofFn (fun f => ?_) rfl rfl
  unfold progSigs; by_cases h : f = "inc"
  · subst h; rfl
  · have h' : (f == "inc") = false := by simp [h]
    simp [h, h', incDs, List.lookup]

theorem inc_lowerFun : lowerFun 11 incSg "inc" incF = some incBody := rfl

open Hoist in
theorem inc_lowerProg : lowerProg 11 incDs = some (progOf [] [] incFs) := by
  have h1 : sigOf noSt noSe incF = some ([("x", .int)], .int) := rfl
  have h3 : body3Ss incBody = true := by
    simp [body3Ss, body3S, ccB, canon, triggers, isNonzeroLit, isLit, incBody]
  have hl : lowerFuns 11 incDs = some incFs := by
    have hf : incDs.funcs = [("inc", incF)] := rfl
    unfold lowerFuns
    rw [inc_progSigs, hf]
    simp [h1, show (incSg).st = noSt from rfl, show (incSg).se = noSe from rfl, show structTable incDs = noSt from rfl, show sealedTable incDs = noSe from rfl, lowerOne, inc_lowerFun, h3, incFs]
  have hn : namesOK incDs = true := by decide
  have hfit : fitsAll [] [] incFs = true := by
    simp [fitsAll, incFs, fitsSs, fitsS, fitsE, fitsEs, fieldListNames, incBody,
      gcScope, funcScope, changeableName,
      Scope.isLocal,
      Scope.enter, Scope.withIfaces, Scope.bind, sigNames, lowerSigOf, kindName, chSs, chS, chE,
      chEs, buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, Id.run, List.forIn_cons,
      List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb]
  simp [lowerProg, hn, withFmt_lowerFuns hl (by decide), hfit, show progStructs incDs = [] from rfl, show progSealeds incDs = [] from rfl, show sealedOK incDs = true by decide]

/-- `inc`'s `FunRel`, from the context of the lowered program (`lowerProg_funRel`), which is
    the context above (`inc_buildCtx`). -/
theorem inc_funRel : FunRel 11 incSg incDs incCtx "main" := by
  have h := lowerProg_funRelF inc_lowerProg
  rwa [inc_buildCtx, inc_progSigs] at h

def incEnv : Env := { pkg := "main", file := 0 }
def incCore : Spec.Core := { locals := [], globals := [], out := "" }
def incSt : St := { cells := #[], closures := #[], out := "", steps := 10 }
def incCall : Spec.Expr := .call (.name "inc") [.lit (.int 5)]
def incCallG : Expr := .call (.ident "inc") [.intLit 5] false

theorem inc_lowerC : lowerC 11 incSg (fun _ => none) incCall = some (.int, incCallG) := rfl

theorem inc_inv3 : Inv3 incCtx "main" incSg (fun _ => none) incCore incSt incEnv := by
  refine ⟨⟨(fun _ _ h => by cases h), rfl, ?_⟩, rfl, rfl, fun x _ => ⟨rfl, fun _ => by simp [incEnv, Env.lookup]⟩,
    fun _ _ => rfl, rfl, (fun _ _ h => nomatch h), fun h => nomatch h⟩
  refine ⟨rfl, fun x hx => ?_⟩
  have ho : incPkg.objs.get? x = none := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> simp [incPkg]
  have hexp : exported x = false := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> decide
  have hpk : incCtx.pkgs.get? incEnv.pkg = some incPkg := by simp [incCtx, incEnv]
  exact ⟨by simp [incEnv, Env.lookup], incPkg, hpk, ho, nameOwner_none incCtx incEnv x incPkg hpk ho hexp⟩

/-- **`calls_correct` on `inc(5)`**, every hypothesis discharged. -/
theorem calls_correct_instance (steps d : Nat) (hs : steps ≤ 10) :
    ∀ N ≥ 11 * d, ERes3 1 .int (isLitE incCall) { incCore with steps } incSt
      ((Spec.eval incDs d incCall).run.run { incCore with steps })
      ((evalExpr incCtx N incEnv incCallG).run.run incSt) :=
  calls_correct incDs incCtx "main" 11 incSg inc_funRel (by omega) (fun _ => none) incCall .int incCallG
    inc_lowerC { incCore with steps } incSt incEnv inc_inv3 (by show 1 * steps ≤ 10; omega) d

/-! galaspec's side, step by step through the unfolding lemmas (`eval` is well-founded). -/

theorem inc_resolve : Spec.resolve incDs [] [] "inc" = .func incF := rfl

theorem inc_eval_arg : (Spec.eval incDs 3 (.lit (.int 5))).run.run { incCore with steps := 9 } =
    (.ok (.int 5), { incCore with steps := 8 }) := by
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.intLit, minInt_eq, maxInt_eq]
  rfl

theorem inc_eval_body :
    (Spec.eval incDs 3 incF.body).run.run { incCore with steps := 8, locals := specFrame incF.params [.int 5] } =
      (.ok (.int 6), { incCore with steps := 5, locals := specFrame incF.params [.int 5] }) := by
  simp only [incF]
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run]
  rw [Spec.eval.eq_def, Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.run_getCore, specFrame, Spec.bind, Spec.resolve,
    Spec.lookupVar, Spec.lookup, Spec.deref, Spec.intLit, Spec.binop, id_pure, minInt_eq, maxInt_eq, Spec.wrap]
  rfl

theorem inc_funcArgs (s : Spec.St) : (Spec.funcArgs incDs 3 incF [.lit (.int 5)]).run.run s =
    (Spec.evalList incDs 3 [.lit (.int 5)]).run.run s := by
  rw [Spec.funcArgs.eq_def]
  refine bindArgs_pos incDs 3 _ _ _ _ ?_ rfl ?_ s
  · intro a ha; simp at ha; subst ha; rfl
  · intro j hj
    have : j = 0 := by simp [incF] at hj; omega
    subst this
    exact ⟨"int", rfl⟩

/-- **galaspec's run of `inc(5)` ends with `6`**, so `calls_correct_instance` speaks of a run
    that ends. -/
theorem inc_spec_ok : (Spec.eval incDs 4 incCall).run.run { incCore with steps := 10 } =
    (.ok (.int 6), { incCore with steps := 5 }) := by
  rw [incCall, eval_call_run incDs 3 9 "inc" _ incF _ rfl inc_resolve, Spec.run_bind_eq]
  rw [inc_funcArgs, evalList_cons_run, inc_eval_arg]
  simp only
  rw [evalList_nil_run]
  simp only
  rw [callFunc_run incDs 3 incF [.int 5] _ (by simp [incF]; exact ⟨.int, Or.inl rfl, rfl⟩) .int (Or.inl rfl) rfl rfl
    (.ok (.int 6)) { incCore with steps := 5 } (by rw [runIn_res]; erw [inc_eval_body]) (by simp)]

/-- **What `calls_correct` then says**: GoCore's run of the lowering, at every depth from
    `11 * 4` on, ends with a related `int`. -/
theorem inc_gocore_ok (N : Nat) (hN : N ≥ 44) :
    ∃ w g', (evalExpr incCtx N incEnv incCallG).run.run incSt = (.ok w, g') ∧ VRel (.int 6) w := by
  have h := calls_correct_instance 10 4 (by decide) N hN
  rw [inc_spec_ok] at h
  obtain ⟨w, g', hg, hv, -⟩ := h
  exact ⟨w, g', hg, hv.1⟩

/-! ## A call of no arguments: `one()`, the step its body pays (step 4a)

`func one() int { return 1 }` called as `one()`. galaspec ticks once at the call and once at
the body's literal; GoCore once, in `callBody`. The arguments cost nothing on either side, so
the call is a step ahead of GoCore only because the body is (`body_strict`). -/

def oneF : Spec.Func :=
  { name := "one", params := [], defaults := [], result := some (.name "int"), body := .lit (.int 1) }

def oneDs : Spec.Decls := { funcs := [("one", oneF)], structs := [], shorthands := [], sealeds := [], unsupported := [] }

def oneSg : Sigs := Sigs.ofFn (fun f => if f = "one" then some ([], .int) else none) (progAr oneDs)

def oneBody : List Stmt := [.ret [.intLit 1]]

def oneFs : List (String × Sig × List Stmt) := [("one", lowerSigOf [] .int, oneBody)]

def onePkg : PkgCtx :=
  ⟨"main", "main", #[[]], (∅ : HashMap String Obj).insert "one" (.func 0 [] (lowerSigOf [] .int) (some oneBody)),
    {}, #[], #[], {}, false⟩

def oneCtx : Ctx := ⟨(∅ : HashMap String PkgCtx).insert "main" onePkg, "main"⟩

theorem one_buildCtx : buildCtx (progOf [] [] oneFs) = oneCtx := by
  simp [buildCtx, progOf, mainPkg, mainDecls, usesStd, oneFs, oneCtx, onePkg, buildPkg, funDecl, Std.HashMap.fold_eq_foldl_toList]

theorem one_progSigs : progSigs oneDs = oneSg := by
  refine progSigs_ofFn (fun f => ?_) rfl rfl
  unfold progSigs; by_cases h : f = "one"
  · subst h; rfl
  · have h' : (f == "one") = false := by simp [h]
    simp [h, h', oneDs, List.lookup]

theorem one_lowerFun : lowerFun 11 oneSg "one" oneF = some oneBody := rfl

open Hoist in
theorem one_lowerProg : lowerProg 11 oneDs = some (progOf [] [] oneFs) := by
  have h1 : sigOf noSt noSe oneF = some ([], .int) := rfl
  have h3 : body3Ss oneBody = true := by
    simp [body3Ss, body3S, ccB, canon, triggers, oneBody]
  have hl : lowerFuns 11 oneDs = some oneFs := by
    have hf : oneDs.funcs = [("one", oneF)] := rfl
    unfold lowerFuns
    rw [one_progSigs, hf]
    simp [h1, show (oneSg).st = noSt from rfl, show (oneSg).se = noSe from rfl, show structTable oneDs = noSt from rfl, show sealedTable oneDs = noSe from rfl, lowerOne, one_lowerFun, h3, oneFs]
  have hn : namesOK oneDs = true := by decide
  have hfit : fitsAll [] [] oneFs = true := by
    simp [fitsAll, oneFs, fitsSs, fitsS, fitsE, fitsEs, fieldListNames, oneBody,
      gcScope, funcScope,
      Scope.enter, Scope.withIfaces, Scope.bind, sigNames, lowerSigOf, kindName,
      buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, Id.run, List.forIn_cons,
      List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb]
  simp [lowerProg, hn, withFmt_lowerFuns hl (by decide), hfit, show progStructs oneDs = [] from rfl, show progSealeds oneDs = [] from rfl, show sealedOK oneDs = true by decide]

theorem one_funRel : FunRel 11 oneSg oneDs oneCtx "main" := by
  have h := lowerProg_funRelF one_lowerProg
  rwa [one_buildCtx, one_progSigs] at h

def oneCall : Spec.Expr := .call (.name "one") []
def oneCallG : Expr := .call (.ident "one") [] false

theorem one_lowerC : lowerC 11 oneSg (fun _ => none) oneCall = some (.int, oneCallG) := rfl

theorem one_inv3 : Inv3 oneCtx "main" oneSg (fun _ => none) incCore incSt incEnv := by
  refine ⟨⟨(fun _ _ h => by cases h), rfl, ?_⟩, rfl, rfl, fun x _ => ⟨rfl, fun _ => by simp [incEnv, Env.lookup]⟩,
    fun _ _ => rfl, rfl, (fun _ _ h => nomatch h), fun h => nomatch h⟩
  refine ⟨rfl, fun x hx => ?_⟩
  have ho : onePkg.objs.get? x = none := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> simp [onePkg]
  have hexp : exported x = false := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> decide
  have hpk : oneCtx.pkgs.get? incEnv.pkg = some onePkg := by simp [oneCtx, incEnv]
  exact ⟨by simp [incEnv, Env.lookup], onePkg, hpk, ho, nameOwner_none oneCtx incEnv x onePkg hpk ho hexp⟩

/-- **galaspec's run of `one()` from 10 steps ends with `1` and 8 steps left**: a step at the
    call, a step at the body's literal. -/
theorem one_spec_ok : (Spec.eval oneDs 3 oneCall).run.run { incCore with steps := 10 } =
    (.ok (.int 1), { incCore with steps := 8 }) := by
  rw [oneCall, eval_call_run oneDs 2 9 "one" _ oneF _ rfl rfl, Spec.run_bind_eq]
  have hargs : (Spec.funcArgs oneDs 2 oneF []).run.run { incCore with steps := 9 } =
      (.ok [], { incCore with steps := 9 }) := by
    rw [Spec.funcArgs.eq_def]
    rw [bindArgs_pos oneDs 2 _ _ _ _ (by simp) rfl (by intro j hj; simp [oneF] at hj)]
    exact evalList_nil_run oneDs 2 _
  rw [hargs]
  simp only
  rw [callFunc_run oneDs 2 oneF [] _ (by simp [oneF]) .int (Or.inl rfl) rfl rfl (.ok (.int 1)) { incCore with steps := 8 }
    ?_ (by simp)]
  rw [runIn_res]
  simp only [oneF]
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.intLit, minInt_eq, maxInt_eq]
  rfl

/-- **The strict count on `one()`**: `calls_correct` from galaspec's run above says GoCore's run
    of `one()`, from 10 steps, ends with a related `int` and at least 9 steps left: the one
    step GoCore takes (its `callBody` tick) is paid for, with the body's step to spare. -/
theorem one_gocore_strict (N : Nat) (hN : N ≥ 33) :
    ∃ w g', (evalExpr oneCtx N incEnv oneCallG).run.run incSt = (.ok w, g') ∧ VRel (.int 1) w ∧ 9 ≤ g'.steps := by
  have h := calls_correct oneDs oneCtx "main" 11 oneSg one_funRel (by omega) (fun _ => none) oneCall .int oneCallG
    one_lowerC { incCore with steps := 10 } incSt incEnv one_inv3 (by decide) 3 N hN
  rw [one_spec_ok] at h
  obtain ⟨w, g', hg, hv, -, -, -, hsp⟩ := h
  unfold SpentN at hsp
  exact ⟨w, g', hg, hv.1, by simp [incSt, oneSg, Sigs.ofFn] at hsp; omega⟩

/-! ## The order result on a program: a recursive `fact` and `g(x) = fact(x) + 1`

`func fact(n int) int { if n <= 1 { return 1 }; return n * fact(n - 1) }` and
`func g(x int) int { return fact(x) + 1 }`: both bodies are `Body3`, both fit the scope gc's
rewrite really builds for them (`gcScope`, computed from the program), so `gc_runs3` says
`Order.gc` leaves them in place. -/

section OrderInstance
open Hoist

def factBody : List Stmt :=
  [.if_ none (.binary "<=" (.ident "n") (.intLit 1)) [.ret [.intLit 1]] none,
   .ret [.binary "*" (.ident "n") (.call (.ident "fact") [.binary "-" (.ident "n") (.intLit 1)] false)]]
def gBody : List Stmt := [.ret [.binary "+" (.call (.ident "fact") [.ident "x"] false) (.intLit 1)]]
def factSig : Sig := lowerSigOf [("n", .int)] .int
def gSig : Sig := lowerSigOf [("x", .int)] .int
def ordPkg : Package :=
  ⟨"main", "main", false, [⟨"m.go", [], [Decl.func "fact" none [] factSig (some factBody),
    Decl.func "g" none [] gSig (some gBody)]⟩]⟩
def ordProg : Program := ⟨[ordPkg]⟩

theorem fact_body3 : Body3 factBody := by simp [Body3, body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, isNonzeroLit, isLit, factBody]
theorem g_body3 : Body3 gBody := by simp [Body3, body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, isNonzeroLit, isLit, gBody]

theorem fact_fits : FitsSs (gcScope ordProg "main" 0 none [] factSig factBody) factBody := by
  simp [FitsSs, FitsS, FitsOS, FitsE, FitsEs, fieldListNames, factBody, afterS, gcScope, funcScope, changeableName, callKind,
    isType, Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.obj?, Scope.env, nameOwner, singleResult, resultCount, Scope.enter,
    Scope.withIfaces, Scope.bind, sigNames, factSig, lowerSigOf, kindName, chSs, chS, chE, chEs, chOS, isTypeObj,
    isVarObj, buildCtx, buildPkg, ordProg, ordPkg, Id.run, List.forIn_cons, List.forIn_nil, List.foldl_cons,
    List.foldl_nil, id_pure, idb, Std.HashMap.getElem_insert, Std.HashMap.getElem?_insert]

theorem g_fits : FitsSs (gcScope ordProg "main" 0 none [] gSig gBody) gBody := by
  simp [FitsSs, FitsS, FitsE, FitsEs, fieldListNames, gBody, gcScope, funcScope, changeableName, callKind,
    isType, Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.obj?, Scope.env, nameOwner, singleResult, resultCount, Scope.enter,
    Scope.withIfaces, Scope.bind, sigNames, gSig, factSig, lowerSigOf, kindName, chSs, chS, chE, chEs,
    isTypeObj, isVarObj, buildCtx, buildPkg, ordProg, ordPkg, Id.run, List.forIn_cons, List.forIn_nil,
    List.foldl_cons, List.foldl_nil, id_pure, idb, Std.HashMap.getElem_insert, Std.HashMap.getElem?_insert]

/-- **`gc_runs3` on the program**: GoCore's model of gc's order leaves `fact` and `g` as written. -/
theorem ordProg_gc :
    declAt (Order.gc ordProg) 0 0 0 = some (.func "fact" none [] factSig (some factBody)) ∧
    declAt (Order.gc ordProg) 0 0 1 = some (.func "g" none [] gSig (some gBody)) :=
  ⟨gc_runs3 ordProg 0 0 0 ordPkg "fact" none [] factSig factBody rfl fact_body3 fact_fits rfl,
   gc_runs3 ordProg 0 0 1 ordPkg "g" none [] gSig gBody rfl g_body3 g_fits rfl⟩

/-! A cross-check computed directly: `Order.gc` on the program, compared with it. The
kernel cannot evaluate `Order.gc` here (its tables are hash maps of strings, and
`String.hash` is opaque to it), so the comparison is run by Lean's evaluator (`#guard`),
not proved; `ordProg_gc` is the proof. -/

#guard declAt (Order.gc ordProg) 0 0 0 == declAt ordProg 0 0 0
#guard declAt (Order.gc ordProg) 0 0 1 == declAt ordProg 0 0 1

/-! The predicate on the shapes of the plain-words description: a division before a call at
the same level excludes a body (`x / z + f(x)`, and `g(x / z, f())`, whose arguments are one
level); inside a call's arguments it does not (`f(x / z) + g()`). -/

theorem body3_div_call :
    ¬ Body3 [.ret [.binary "+" (.binary "/" (.ident "x") (.ident "z")) (.call (.ident "f") [.ident "x"] false)]] := by
  simp [Body3, body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, isNonzeroLit, isLit, PK.differs]

theorem body3_div_arg_call :
    ¬ Body3 [.ret [.call (.ident "g") [.binary "/" (.ident "x") (.ident "z"), .call (.ident "f") [] false] false]] := by
  simp [Body3, body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, isNonzeroLit, PK.differs]

theorem body3_div_inside_call :
    Body3 [.ret [.binary "+" (.call (.ident "f") [.binary "/" (.ident "x") (.ident "z")] false)
      (.call (.ident "g") [] false)]] := by
  simp [Body3, body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, isNonzeroLit, isLit, PK.differs]

end OrderInstance

end Gala.M5
