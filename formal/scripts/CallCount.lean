/-
  # How much of a corpus steps 3a to 4c2c cover

      lake env lean --run scripts/CallCount.lean <file.json or directory>...

  For each Core JSON document (as `galacore` exports a `.gala` file), each function is
  sorted by the first reason the lowering leaves it out, in this order, or counted as lowered:
  `unit-result` (no result), `signature` (a parameter or result not `int`, `bool`,
  `string` or a struct of the table; a recursive struct is one), `nested-struct-field` (a
  struct the table leaves out though each field's type is in it), `param-names`,
  `loop-type-temp` (the transformer loops it and a typed temporary's type is named as a
  temporary, `typesSeen`), then, for a body the lowering rejects: `reads-package-level`
  (it names a package-level variable), `named-args-or-defaults` (a call of a program
  function names an argument or leaves one out), `calls-outside` (it calls something not
  lowered: another function left out, `Println`, a constructor, a lambda, ...),
  then, for a body with a `match` (step 4c1 lowers a `match` on a sealed value at a tail,
  its arms' patterns a case's extractor with binders or `_`, a catch-all `_` or a binder;
  step 4c2 adds a guard on an extractor, and a `match` on an `int`, `bool` or `string`
  with literal patterns, guarded `_`s and a last `_` or binder; step 4c2c takes `return x
  match {..}` as the tail `match` it is), the first of:
  `match-literal-sub` (a literal sub-pattern: `case Rect(w, 3)`),
  `match-struct` (a struct's extractor), `match-nested` (an extractor inside an extractor),
  `match-interp` (the body interpolates a string, `s"..."`), `match-statement` (a `match`
  as a statement of a block), `match-value` (a `match` used as a value inside an expression:
  the transformer's IIFE), `match-non-tail` (a `match` `return`ed from inside a statement or
  a lambda), `match-guard-catchall` (a guard on a catch-all
  `_` or binder of a sealed parameter), `match-guard-binder` (a guard on a binder of a
  subject that is not a sealed parameter: `case n if n < 0`), `match-guard-unread` (a guarded extractor, on a parameter of a sealed type, with a
  binder its guard or its body does not read: the transformer binds, in each block, only the binders the block
  refers to), `match-expression` (any other); `return-in-iife` (a `return` inside an arm of an
  `if` used as a value: Go's would leave the IIFE, GALA's the function), `tail-loop-refused`
  (the transformer loops it, `loopGate`, and the loop lowering refuses it where the
  recursive one would not), `var-struct-field-read` (a field read through a `var` field of a
  struct type, `s.B.Y`), `body-shape` (anything else). A lowered body (`lowerFun`) is
  `order-predicate` when `Body3` fails (`Gala/M5/CallOrder.lean`; `order-predicate-struct`
  when the body has a field read, a `Get` call or a struct literal), `changeable-param` when
  a call may change a parameter (`chSs`: a function literal assigns it), `not-fit` when it
  does not fit the scope gc's rewrite gives it in the program of the file's lowered
  functions (`fitsSs`, the check `lowerProg` makes, `Gala/M5/Prog.lean`), else
  `lowered-step3c` when it is a self-tail-call loop, `lowered-step3b` when it needs step 3b
  (an `if` used as a value, or one as its last value), else `lowered`. The functions the lowering calls are the
  greatest set whose bodies lower calling only each other. Run on constant-folded
  programs, as galaspec runs them. Each file with a function of the lowered kinds is also
  counted as a whole program (step 3d's `lowerProg`, which lowers every such function or
  none): `program-lowered`, or refused for its names (`namesOK`), for a function that does
  not lower (`lowerFuns`), or for a body that does not fit gc's scope (`fitsAll`). A
  development tool for `formal/COVERAGE.md`.

  Step 5a1: a function named `main` with no result is sorted on its own, not as
  `unit-result`: `main-lowered` (`lowerMain` lowers it, `Body3`, and it fits gc's scope in
  the file of the lowered functions with `main` added, and `import "fmt"` where it prints), else
  `main-order-predicate`, `main-not-fit` or `main-refused` (`lowerMain` does not lower it).
  A whole program is counted `program-whole` when its `main` is `main-lowered`, `lowerProg`
  lowers its other functions, every function is `main` or of the lowered kinds, and it
  declares no package-level variable and nothing outside the subset (the programs step
  5a2's theorems will be about). The rows `program-whole-if-match-value` and
  `program-whole-if-match-statement` count the programs that would be whole if the
  functions of that row lowered too (step 4's deferred rows, with a program column).
  Step 5a2: `program-lowered-whole` counts the programs `lowerProgram` accepts (the
  whole-program theorems' hypothesis; `program-lowered-whole-11` at `K = 11`, the smallest
  `K` the theorems allow and the instances' one), each named on stderr; `program-package-vars` the programs with a
  `main` that declare a package-level variable, which `lowerProgram` refuses.
-/
import Gala.Json
import Gala.Const
import Gala.M5.CallOrder
import Gala.M5.Prog
import Gala.M5.Program

open Gala Gala.Spec Gala.M5

/-- Every subexpression, the expression included. -/
partial def subs (e : Expr) : List Expr :=
  e :: match e with
  | .unary _ x | .select x _ | .paren x | .incdec _ x | .named _ x => subs x
  | .lambda _ _ b => subs b
  | .binary _ l r => subs l ++ subs r
  | .call c as => subs c ++ as.flatMap subs
  | .tuple es | .block es | .interp es => es.flatMap subs
  | .ifExpr c a b => subs c ++ subs a ++ subs b
  | .ifStmt c a b => subs c ++ subs a ++ (b.map subs).getD []
  | .mtch s cs => subs s ++ cs.flatMap fun (_, g, b) => (g.map subs).getD [] ++ subs b
  | .ret v => (v.map subs).getD []
  | .assign _ ts vs => ts.flatMap subs ++ vs.flatMap subs
  | .decl _ _ _ _ vs => vs.flatMap subs
  | _ => []

/-- The `match`es at tails of `e`: `e`'s own, a block's last value's, an arm's, a
    `return`ed one's (step 4c2c). -/
partial def tailMatches (e : Expr) : Nat :=
  match e with
  | .mtch _ cs => 1 + (cs.map fun (_, _, b) => tailMatches b).sum
  | .paren x => tailMatches x
  | .block es => (es.getLast?.map tailMatches).getD 0
  | .ifExpr _ a b => tailMatches a + tailMatches b
  | .ifStmt _ a b => tailMatches a + (b.map tailMatches).getD 0
  | .ret (some x@(.mtch ..)) => tailMatches x
  | _ => 0

/-- The operands of an expression that are used as values: a call's arguments, an operator's
    operands, a declaration's value, a field read's target, an `if`'s condition, a
    `match`'s subject, the parts of a tuple or an interpolation. -/
def valueSubs : Expr → List Expr
  | .unary _ x | .select x _ | .paren x | .named _ x => [x]
  | .binary _ l r => [l, r]
  | .call _ as | .tuple as | .interp as => as
  | .ifExpr c a b => [c, a, b]
  | .ifStmt c _ _ => [c]
  | .mtch s _ => [s]
  | .decl _ _ _ _ vs | .assign _ _ vs => vs
  | _ => []

/-- Every pattern, sub-patterns included. -/
partial def subPats (p : Pat) : List Pat :=
  p :: match p with
  | .tuple ps | .extract _ ps => ps.flatMap subPats
  | _ => []

/-- Why a body holding a `match` is not lowered (step 4c1), the first reason in the
    docstring's order. -/
def matchReason (ds : Decls) (sealedName : String → Bool) (body : Expr) (es : List Expr) : String :=
  let arms := es.flatMap fun | .mtch _ cs => cs | _ => []
  let sealedArms := es.flatMap fun | .mtch (.name x) cs => if sealedName x then cs else [] | _ => []
  let tops := arms.map (·.1)
  let inner := tops.flatMap fun p => (subPats p).drop 1
  let isLit := fun (p : Pat) => match p with | .lit _ => true | _ => false
  if inner.any isLit then "match-literal-sub"
  else if (tops ++ inner).any (fun | .extract c _ => (ds.structs.lookup c).isSome | _ => false) then "match-struct"
  else if inner.any (fun | .extract .. => true | _ => false) then "match-nested"
  else if es.any (fun | .interp _ => true | _ => false) then "match-interp"
  else if es.any (fun | .block ss => ss.dropLast.any (fun | .mtch .. => true | _ => false) | _ => false) then
    "match-statement"
  else if (es.filter fun | .mtch .. => true | _ => false).length > tailMatches body then
    (if es.any (fun e => (valueSubs e).any fun | .mtch .. => true | _ => false) then "match-value" else "match-non-tail")
  else if sealedArms.any (fun a => a.2.1.isSome && match a.1 with
      | .wild => true
      | .name x => (ds.variant? x).isNone
      | _ => false) then "match-guard-catchall"
  else if arms.any (fun a => a.2.1.isSome && match a.1 with
      | .name x => (ds.variant? x).isNone
      | _ => false) then "match-guard-binder"
  else if sealedArms.any (fun a => match a.1, a.2.1 with
      | .extract _ ps, some g =>
        let reads := fun (e : Expr) => (subs e).filterMap fun | .name y => some y | _ => none
        let rg := reads g
        let rb := reads a.2.2
        ps.any fun | .name x => !rg.contains x || !rb.contains x | _ => false
      | _, _ => false) then "match-guard-unread"
  else "match-expression"

/-- The arms of the `if`s used as values (IIFEs) in `e`; with `tail`, `e` is a tail (a
    function's last value, or an arm's), whose own `if` is no IIFE. Lambdas are not
    entered. -/
partial def iifeArms (tail : Bool) (e : Expr) : List Expr :=
  match e with
  | .ifExpr c a b => (if tail then [] else [a, b]) ++ iifeArms false c ++ iifeArms tail a ++ iifeArms tail b
  | .ifStmt c a b => iifeArms false c ++ iifeArms tail a ++ ((b.map (iifeArms tail)).getD [])
  | .block es => match es.reverse with
    | [] => []
    | l :: rest => rest.flatMap (iifeArms false) ++ iifeArms tail l
  | .ret v => (v.map (iifeArms false)).getD []
  | .lambda .. => []
  | e => (subs e).tail.flatMap fun x => match x with
    | .ifExpr .. => iifeArms false x
    | _ => []

/-- A body that needs step 3b: an `if` used as a value, or one as its last value. -/
def usesIf (body : Expr) : Bool :=
  (subs body).any (fun | .ifExpr .. => true | _ => false) ||
  match body with
  | .block ss => match ss.getLast? with
    | some (.ifStmt _ _ (some _)) => true
    | _ => false
  | .ifStmt _ _ (some _) => true
  | _ => false

def K : Nat := 1000000

/-- Step 4a's shapes in a lowered body: a field read, a method call on one, a literal. -/
partial def hasStructE : GoCore.Full.Expr → Bool
  | .selector .. | .composite .. => true
  | .funcLit _ b => b.any hasStructS
  | .paren x | .unary _ x | .keyValue _ x => hasStructE x
  | .binary _ x y => hasStructE x || hasStructE y
  | .call f as _ => hasStructE f || as.any hasStructE
  | _ => false
where hasStructS : GoCore.Full.Stmt → Bool
  | .decl (.value _ [.mk _ _ es]) => es.any hasStructE
  | .ret es => es.any hasStructE
  | .block ss => ss.any hasStructS
  | .if_ _ c b els => hasStructE c || b.any hasStructS || (els.map hasStructS).getD false
  | .assign _ l r => l.any hasStructE || r.any hasStructE
  | .for_ _ _ _ b => b.any hasStructS
  | _ => false

def hasStructS := hasStructE.hasStructS

def baseName (n : String) : Bool := (tyKindS (.name n)).isSome

/-- A struct the table leaves out though each field's type is a base type or in the table
    (0 since step 4b1; a recursive struct's own field is not in the table, so it counts as
    `signature`). -/
def nestedStruct (ds : Decls) (n : String) : Bool :=
  match ds.structs.lookup n with
  | some fs => (structTable ds n).isNone && fs.all fun f => match f.type with
    | some (.name m) => baseName m || (structTable ds m).isSome
    | _ => false
  | none => false

/-- A signature of base kinds and structs, one of them a struct with a struct field. -/
def nestedRefused (ds : Decls) (F : Func) : Bool :=
  let tys := F.result :: F.params.map (·.type)
  tys.all (fun | some (.name n) => baseName n || (structTable ds n).isSome || nestedStruct ds n | _ => false) &&
    tys.any (fun | some (.name n) => nestedStruct ds n | _ => false)

/-- The functions the lowering calls: start from every function with a signature of the
    kinds, drop those whose body does not lower, until nothing changes. -/
partial def fixSigs (ds : Decls) (sg0 : Sigs) (names : List String) : Sigs :=
  -- Each round keeps the names whose bodies lower calling only the names kept so far; the
  -- table is rebuilt from the names, so no earlier round's lowering is rerun.
  let sg : Sigs := { sg0 with fn := fun f => if names.contains f then sg0 f else none }
  let names' := names.filter fun f => match ds.funcs.lookup f with
    | some F => (lowerFun K sg f F).isSome
    | none => false
  if names'.length == names.length then sg else fixSigs ds sg0 names'

def reason (ds : Decls) (globals : List String) (sg0 sg : Sigs) (fs : List (String × GoCore.Full.Sig × List GoCore.Full.Stmt))
    (f : String) (F : Func) : String :=
  if F.result.isNone then "unit-result"
  else match sigOf (structTable ds) (sealedTable ds) F with
  | none => if nestedRefused ds F then "nested-struct-field" else "signature"
  | some (xks, ρ) =>
    let names := xks.map (·.1)
    if !decide (ParamsOK names) then "param-names"
    else if loopGate f names.length F.body && !typesSeen xks then "loop-type-temp"
    else match lowerFun K sg f F with
    | some lb =>
      if !body3Ss lb then (if lb.any hasStructS then "order-predicate-struct" else "order-predicate")
      else if (GoCore.Full.Hoist.chSs (fun _ _ => false) false lb).any names.contains then "changeable-param"
      else if !fitsSs (gcScope (progOf (progStructs ds) (progSealeds ds) fs (usesFmt fs)) "main" 0 none [] (lowerSigOf xks ρ) lb) lb then "not-fit"
      else if loopGate f names.length F.body then "lowered-step3c"
      else if usesIf F.body then "lowered-step3b" else "lowered"
    | none =>
      -- `fixSigs` dropped `f` itself, so the recursive lowering is tried with `f` put back.
      if loopGate f names.length F.body &&
          (lowerBody K { sg with fn := fun g => if g = f then sg0 f else sg g } F).isSome then "tail-loop-refused" else
      let es := subs F.body
      -- A name the body declares (`val`, `var`) is a local, shadowing a package-level one.
      let locals := names ++ es.flatMap (fun | .decl _ ns _ _ _ => ns | _ => [])
      if es.any (fun | .name x => globals.contains x && !locals.contains x | _ => false) then
        "reads-package-level"
      else if es.any (fun
          | .call (.name g) as => match ds.funcs.lookup g with
            | some G => as.any isNamed || as.length < G.params.length
            | none => false
          | _ => false) then "named-args-or-defaults"
      else if es.any (fun
          -- a constructor is not a call outside: a struct's or a case's is lowered
          | .call (.name g) _ => (sg g).isNone && (ds.structs.lookup g).isNone && (ds.variant? g).isNone
          | .call _ _ => true
          | _ => false) then "calls-outside"
      else if es.any (fun | .mtch .. => true | _ => false) then
        matchReason ds (fun x => F.params.any fun p => p.name == x && match p.type with
          | some (.name n) => (ds.sealeds.lookup n).isSome
          | _ => false) F.body es
      else if (iifeArms true F.body).any (fun a => (subs a).any (fun | .ret _ => true | _ => false)) then
        "return-in-iife"
      -- A field read through a `var` field of some struct of the program (`s.B.Y`): the
      -- lowering reads through a `val` field (`s.A.Get().Y`), not a `var` one (step 4b1).
      else if es.any (fun
          | .select (.select _ b) _ => ds.structs.any fun (_, fs) => fs.any fun fd => fd.name == b && fd.mutable
          | _ => false) then "var-struct-field-read"
      -- A nullary case written bare, `Empty` (the CLI lowers it since #1519; the lowering does not yet).
      else if es.any (fun
          | .name x => !locals.contains x && (ds.variant? x).isSome
          | _ => false) then "bare-nullary-case"
      -- `==` or `!=` of sealed values: not lowered (Go compares the struct, GALA the case).
      else if es.any (fun
          | .binary op l r => (op == "==" || op == "!=") && ((subs l ++ subs r).any fun
              | .call (.name c) _ => (ds.variant? c).isSome
              | .name x => xks.any (fun xk => xk.1 == x && (match xk.2 with | .sealed_ .. => true | _ => false))
              | _ => false)
          | _ => false) then "sealed-eq"
      else "body-shape"

/-- The lowered program with `main` added: its body declared in `main`'s file, which also
    imports `fmt` where `main` calls it (step 5a1; step 5a2's `lowerProgram`). -/
def withMain (p : GoCore.Full.Program) (lb : List GoCore.Full.Stmt) : GoCore.Full.Program :=
  match p.packages with
  | pk :: rest => match pk.files with
    | [f] =>
      -- The CLI imports `fmt` only where it calls it (Go rejects an unused import).
      let f' : GoCore.Full.File := ⟨f.name, f.imports ++
        (if fmtSs lb && !f.imports.any (·.path == "fmt") then [⟨"", "fmt"⟩] else []),
        f.decls ++ [.func "main" none [] (.mk [] [] false) (some lb)]⟩
      ⟨{ pk with files := [f'] } :: rest⟩
    | _ => p
  | [] => p

/-- `main`'s row (step 5a1). -/
def mainReason (ds : Decls) (sg : Sigs) (fs : List (String × GoCore.Full.Sig × List GoCore.Full.Stmt))
    (F : Func) : String :=
  match lowerMain K ds sg F with
  | none => "main-refused"
  | some lb =>
    if !body3Ss lb then "main-order-predicate"
    else if !fitsSs (gcScope (withMain (progOf (progStructs ds) (progSealeds ds) fs (usesFmt fs)) lb) "main" 0 none []
        (.mk [] [] false) lb) lb then "main-not-fit"
    else "main-lowered"

/-- A whole program step 5a2 is about: `main` lowered, every other function of the lowered
    kinds and lowered (`lowered` names them), no package-level variable, nothing outside the
    subset. -/
def wholeProg (ds : Decls) (gs : List GlobalDecl) (lowered : String → Bool) (mainLowered : Bool) : Bool :=
  gs.isEmpty && ds.unsupported.isEmpty && namesOK ds && sealedOK ds && mainLowered &&
  ds.funcs.all (fun (f, _) => f == "main" || lowered f)

def main (args : List String) : IO UInt32 := do
  let mut counts : Std.HashMap String Nat := {}
  let mut paths : Array System.FilePath := #[]
  for a in args do
    if ← System.FilePath.isDir a then
      for e in ← System.FilePath.readDir a do
        if e.path.extension == some "json" then paths := paths.push e.path
    else paths := paths.push a
  for path in paths do
    let text ← IO.FS.readFile path
    match Spec.Json.parse text with
    | .error e => IO.eprintln s!"{path}: {e}"
    | .ok p =>
      if (lowerProgram K p).isSome then
        counts := counts.insert "program-lowered-whole" (counts.getD "program-lowered-whole" 0 + 1)
        IO.eprintln s!"program-lowered-whole: {path}"
        -- A smaller `K` only bounds the call-free expressions more tightly (`lowerLeaf`).
        if (lowerProgram 11 p).isSome then
          counts := counts.insert "program-lowered-whole-11" (counts.getD "program-lowered-whole-11" 0 + 1)
      let p := foldConstants p
      let (ds, gs) := collect p
      let globals := gs.flatMap (·.names)
      -- Step 5b: code may call `fmt` where nothing of the program is named `fmt`.
      let sg0 := progSigs ds (fmOK ds)
      let sg := fixSigs ds sg0 (ds.funcs.filterMap fun (f, _) => (sg0 f).map fun _ => f)
      let fs := ds.funcs.filterMap fun (f, F) => do
        let _ ← sg f
        let (xks, ρ) ← sigOf (structTable ds) (sealedTable ds) F
        let lb ← lowerFun K sg f F
        pure (f, lowerSigOf xks ρ, lb)
      -- Whole programs: `lowerProg` lowers every function of the lowered kinds, or none.
      if (ds.funcs.any fun (_, F) => (sigOf (structTable ds) (sealedTable ds) F).isSome) then
        let k := if !namesOK ds then "program-refused-names"
          else if !sealedOK ds then "program-refused-sealed-names"
          else match withFmt usesFmt (fmOK ds) (fun u => lowerFuns K ds u) with
          | none => "program-refused-lowering"
          | some (u, lfs) => if fitsAll (progStructs ds) (progSealeds ds) lfs u then "program-lowered" else "program-refused-fit"
        counts := counts.insert k (counts.getD k 0 + 1)
      let rs := ds.funcs.map fun (f, F) =>
        (f, if f == "main" && F.result.isNone then mainReason ds sg fs F else reason ds globals sg0 sg fs f F)
      -- Whole programs (step 5a1), and the programs a deferred `match` row holds back.
      let lowered := fun (f : String) => (rs.lookup f).any (·.startsWith "lowered")
      let bump := fun (c : Std.HashMap String Nat) (k : String) => c.insert k (c.getD k 0 + 1)
      if let some M := ds.funcs.lookup "main" then
        if !gs.isEmpty then counts := bump counts "program-package-vars"
        if wholeProg ds gs lowered ((rs.lookup "main") == some "main-lowered") then counts := bump counts "program-whole"
        for row in ["match-value", "match-statement"] do
          let extra := fun (f : String) => (rs.lookup f) == some row
          if ds.funcs.any (fun (f, _) => extra f) then
            let sgX : Sigs := { sg with fn := fun g => if extra g then sg0 g else sg g }
            -- A lower bound: a function calling one of the extra ones stays `calls-outside`.
            -- The extra functions' bodies are not lowered here: `main`'s order and fit are
            -- checked in the file of the functions that lower, the extra ones declared there
            -- with their signatures and an empty body.
            let fsX := fs ++ ds.funcs.filterMap fun (f, F) => if extra f then
              (sigOf (structTable ds) (sealedTable ds) F).map fun (xks, ρ) => (f, lowerSigOf xks ρ, []) else none
            if wholeProg ds gs (fun f => lowered f || extra f) (mainReason ds sgX fsX M == "main-lowered") then
              counts := bump counts ("program-whole-if-" ++ row)
      for (f, F) in ds.funcs do
        let r := ((rs.lookup f).getD "")
        counts := counts.insert r (counts.getD r 0 + 1)
        -- Step 4a's share: a lowered function with a struct in its signature or body.
        if r.startsWith "lowered" then
          let ks : List Kind := match sigOf (structTable ds) (sealedTable ds) F with
            | some (xks, ρ) => ρ :: xks.map (·.2)
            | none => []
          let sk := ks.any fun k => match k with | .struct_ .. => true | _ => false
          let sb := match lowerFun K sg f F with
            | some lb => lb.any hasStructS
            | none => false
          if sk || sb then counts := counts.insert "lowered-with-structs" (counts.getD "lowered-with-structs" 0 + 1)
          let ss := ks.any fun k => match k with | .sealed_ .. => true | _ => false
          if ss then counts := counts.insert "lowered-with-sealed" (counts.getD "lowered-with-sealed" 0 + 1)
          if (subs F.body).any (fun | .mtch .. => true | _ => false) then
            counts := counts.insert "lowered-with-match" (counts.getD "lowered-with-match" 0 + 1)
      -- Step 4b: each sealed type in the table, or the first reason it is not.
      for (t, vs) in ds.sealeds do
        counts := counts.insert "sealed-types" (counts.getD "sealed-types" 0 + 1)
        let inTable := (sealedTable ds t).isSome
        let ftys := vs.flatMap fun v => v.fields.map (·.type)
        let r := if inTable then "sealed-in-table"
          else if ftys.any (fun ty => match ty with | some (.name m) => m == t | _ => false) then "sealed-recursive"
          else if ftys.any (fun t => match t with
              | some (.name m) => (ds.structs.lookup m).isSome || (ds.sealeds.lookup m).isSome
              | _ => false) then "sealed-with-struct-field"
          else if vs.any (fun v => v.fields.any (·.mutable)) then "sealed-var-field"
          else if ds.unsupported.contains "method" then "sealed-program-methods"
          else if vs.any (fun v => v.fields.any fun fd =>
              (sealedMethodNames (vs.map fun w => (w.name, 0, []))).contains fd.name) then "sealed-field-method-name"
          else if (casesOf 1 vs).any (fun cs => !slotsAgree cs) then "sealed-slot-clash"
          else if (casesOf 1 vs).any (fun cs => !arityOK cs) then "sealed-case-arity"
          else if (casesOf 1 vs).any (fun cs => !tagsOK cs) then "sealed-tag-clash"
          else if (casesOf 1 vs).isSome then "sealed-slot-clash"
          else "sealed-field-type"
        counts := counts.insert r (counts.getD r 0 + 1)
        -- Two cases of one tag are refused by `sealedTable` (`tagsOK`), counted above.
        -- Case fields named so that `Apply`'s parameter shadows what its body reads (`sealedOK`).
        if inTable && vs.any (fun v => v.fields.any fun fd =>
            fd.name == "_" || fd.name == "std" || fd.name == t || fd.name == tagName t v.name || fd.name == "_variant") then
          counts := counts.insert "sealed-apply-param-name" (counts.getD "sealed-apply-param-name" 0 + 1)
        -- Names the transformer rewrites and the lowering does not model (`sealedOK`): a type or
        -- case name holding `_` (length-prefixed tag constant), a field named like a Go
        -- predeclared identifier (renamed `Apply` parameter).
        if inTable && (t.toList.contains '_' || vs.any fun v => v.name.toList.contains '_' ||
            v.fields.any fun fd => goPredeclared.contains fd.name) then
          counts := counts.insert "sealed-renamed-name" (counts.getD "sealed-renamed-name" 0 + 1)
  -- Every reason, a zero included.
  for r in ["unit-result", "signature", "nested-struct-field", "param-names", "reads-package-level",
      "named-args-or-defaults",
      "calls-outside", "match-literal-sub", "match-struct", "match-nested",
      "match-interp", "match-statement", "match-value", "match-non-tail", "match-guard-catchall", "match-guard-binder", "match-guard-unread", "match-expression", "return-in-iife", "tail-loop-refused", "loop-type-temp", "var-struct-field-read",
      "body-shape",
      "order-predicate", "order-predicate-struct", "not-fit", "changeable-param", "lowered-step3c",
      "lowered-step3b", "lowered", "lowered-with-structs", "lowered-with-sealed", "lowered-with-match",
      "program-lowered", "program-refused-names", "program-refused-lowering", "program-refused-fit",
      "main-lowered", "main-order-predicate", "main-not-fit", "main-refused", "program-whole",
      "program-whole-if-match-value", "program-whole-if-match-statement",
      "program-lowered-whole", "program-lowered-whole-11", "program-package-vars",
      "bare-nullary-case", "sealed-eq", "program-refused-sealed-names",
      "sealed-types", "sealed-in-table", "sealed-recursive", "sealed-with-struct-field", "sealed-var-field",
      "sealed-program-methods", "sealed-field-method-name", "sealed-slot-clash", "sealed-field-type", "sealed-apply-param-name", "sealed-renamed-name", "sealed-case-arity", "sealed-tag-clash"] do
    IO.println s!"{r} {counts.getD r 0}"
  return 0
