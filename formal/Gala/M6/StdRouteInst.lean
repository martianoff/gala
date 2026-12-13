/-
  # M7: the std route on small programs

  `boxProg` is `struct P(x int)` with `func main() { Println(P(1).x) }`, its Core JSON as
  the exporter writes it. Its lowering `boxLq` declares the struct in `main` and holds
  `stdExcerpt`. `boxQ std` is that `main` beside the standard library `std`.

  - With `stdExcerptS` plus a method of `Option` the excerpt does not have, the validator
    accepts (`validated K=..: init ..`) and GoCore runs it as galaspec does: the extra
    method changes nothing, as `validateStd_correct` says of any such context.
  - It refuses a `std` that declares `uint8`, a name the excerpt's bodies take as Go's; a
    `std` missing an excerpt declaration; a dot import in `main`; two packages of one path.
  - `runProgramAt_init` on a program whose `std` has a poisoned variable.

  Lean's kernel does not evaluate `buildCtx` (its hash maps), so these are `#guard`s, run
  by the compiled evaluator, as `validate` runs in CI.
-/
import Gala.M6.Validate
import Gala.M6.InitCheckInst
import Gala.Json

namespace Gala.M6.StdRouteInst

open Gala.GoCore.Full Gala.M5 Gala.M6

/-- `struct P(x int)`, `func main() { Println(P(1).x) }`, as Core JSON. -/
def boxJson : String := r#"{"core":12,"files":[{"kind":"file","pos":{"line":1,"col":1,"off":0,"end":66},"path":"main.gala","package":"main","decls":[{"kind":"struct","pos":{"line":3,"col":1,"off":14,"end":29},"name":"P","type-params":[],"shorthand":true,"fields":[{"kind":"field","pos":{"line":3,"col":10,"off":23,"end":28},"name":"x","type":{"kind":"type-name","pos":{"line":3,"col":12,"off":25,"end":28},"package":"","name":"int","args":[]},"mutable":false,"default":null}]},{"kind":"func","pos":{"line":5,"col":1,"off":31,"end":66},"name":"main","receiver":null,"type-params":[],"params":[],"result":null,"body":{"kind":"block","pos":{"line":5,"col":13,"off":43,"end":66},"stmts":[{"kind":"call","pos":{"line":6,"col":5,"off":49,"end":64},"callee":{"kind":"name","pos":{"line":6,"col":5,"off":49,"end":56},"name":"Println"},"args":[{"kind":"select","pos":{"line":6,"col":13,"off":57,"end":63},"target":{"kind":"call","pos":{"line":6,"col":13,"off":57,"end":61},"callee":{"kind":"name","pos":{"line":6,"col":13,"off":57,"end":58},"name":"P"},"args":[{"kind":"int","pos":{"line":6,"col":15,"off":59,"end":60},"text":"1","hint":{"type":"int"}}]},"name":"x"}]}]}}]}]}"#

def boxProg : Gala.Spec.Program :=
  match Gala.Spec.Json.parse boxJson with
  | .ok p => p
  | .error _ => ⟨[]⟩

/-- The least `K` lowering `boxProg`, and the lowering. -/
def boxK : Nat := ((leastK boxProg kCap).map (·.1)).getD 0
def boxLq : Program := ((leastK boxProg kCap).map (·.2)).getD ⟨[]⟩

/-- The lowering's `main`. -/
def boxMain : Package := (mainPkgOf boxLq).getD { path := "", name := "", files := [] }

/-- `func (o Option[T]) Extra() bool { return true }`, a method the excerpt does not have. -/
def extraMethod : Decl := optMethodDecl "o" "Extra" [.ret [.ident "true"]]

/-- `stdExcerptS` with `ds` added to `option.gen.go`, less the files named in `drop`. -/
def stdWith (ds : List Decl) (drop : List String := []) : Package :=
  { stdExcerptS with files := (stdExcerptS.files.filter (!drop.contains ·.name)).map fun f =>
      if f.name == "option.gen.go" then { f with decls := f.decls ++ ds } else f }

deriving instance BEq for Outcome

def boxQ (std : Package) (main : Package := boxMain) (more : List Package := []) : Program :=
  ⟨[main, std] ++ more⟩

/-- `out` names `s`. -/
def mentions (out s : String) : Bool := (out.splitOn s).length > 1

#guard boxK == 11
#guard (boxLq.packages.map (·.path)) == ["main", stdPath]
-- A `std` with more than the excerpt: validated, and it runs as galaspec does.
#guard check boxProg (boxQ (stdWith [extraMethod])) == (s!"validated K={boxK}: init D=0 S=0", 0)
-- What that verdict stands for (`validateStd_of`), at the `K`, `D` and `S` it prints.
#guard validateStd boxK 0 0 boxProg (boxQ (stdWith [extraMethod]))
#guard runProgramAt .gc (boxQ (stdWith [extraMethod])) 1000 1000 == (.ok, (Gala.Spec.run boxProg 1000).2)
#guard (Gala.Spec.run boxProg 1000).2 == "1\n"
-- Refused: `std` declares `uint8`, which the excerpt's tag constants take as Go's.
#guard check boxProg (boxQ (stdWith [.type [.mk "uint8" [] false (.ident "int")]])) ==
  (s!"rejected K={boxK}: the standard library does not hold the excerpt: [no uint8]; init ok D=0 S=0 globals=0 cells=0 maps=0", 1)
-- Refused: `std` without `tuple.gen.go`.
#guard mentions (check boxProg (boxQ (stdWith [] ["tuple.gen.go"]))).1 "[Tuple]"
-- Refused: a dot import in `main`.
#guard mentions (check boxProg (boxQ (stdWith [])
    { boxMain with files := boxMain.files.map fun f => { f with imports := f.imports ++ [⟨".", stdPath⟩] } })).1 "main dot-imports"
-- Refused: two packages of one path.
#guard mentions (check boxProg (boxQ (stdWith []) boxMain [stdWith []])).1 "two packages have the same path"

-- `runProgramAt_init` on a `std` with a poisoned variable: the run is the initialization
-- loop, then `main` from the state it ends in.
#guard runProgramAt .gc InitInst.quietProg 50 50 ==
  finish (match initRun InitInst.quietProg 50 50 with
    | (.ok (), σ) => (tryCatch (mainCall (buildCtx (Order.gc InitInst.quietProg)) 50)
        (endH (buildCtx (Order.gc InitInst.quietProg)) 50)).run.run σ
    | (.error e, σ) => (endH (buildCtx (Order.gc InitInst.quietProg)) 50 e).run.run σ)

end Gala.M6.StdRouteInst
