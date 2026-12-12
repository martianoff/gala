/-
  # M7: the initialization check on small programs

  Each program below is a lone `func main() {}` with one more package. `initCheck` accepts
  a `std` whose variable's initializer GoCore does not model, which is poisoned, and that
  poison is the same at a larger budget (`initCheck_cells`). It rejects initialization
  that prints, panics, stops in a package outside `quietInitPackages`, or makes a variable
  of main. `shapeError` rejects a package outside `initPackages` without running it.

  Lean's kernel does not evaluate `buildCtx` (its hash maps), so these are `#guard`s, run
  by the compiled evaluator, as `validate` runs the check in CI on the real `std`.
-/
import Gala.M6.Validate

namespace Gala.M6.InitInst

open Gala.GoCore.Full Gala.M6

def noSig : Sig := .mk [] [] false

def mainFn : Decl := .func "main" none [] noSig (some [])

/-- `main` with the declarations `ds` before `func main`. -/
def mainPkg (ds : List Decl := []) : Package :=
  { path := "main", name := "main", files := [⟨"main.go", [], ds ++ [mainFn]⟩] }

def pkg (path name : String) (imports : List Import) (ds : List Decl) : Package :=
  { path, name, files := [⟨"a.go", imports, ds⟩] }

def varD (x : String) (e : Expr) : Decl := .value false [.mk [x] none [e]]

def initD (body : List Stmt) : Decl := .func "init" none [] noSig (some body)

def std := "martianoff/gala/std"

/-- `std` with `var a = 1` and `var b` initialized by a construct outside GoCore. -/
def quietProg : Program :=
  ⟨[mainPkg, pkg std "std" [] [varD "a" (.intLit 1), varD "b" (.unsupported "reflect")]]⟩

/-- `std` whose `init` prints. -/
def printProg : Program :=
  ⟨[mainPkg, pkg std "std" [⟨"", "fmt"⟩]
    [initD [.expr (.call (.selector (.ident "fmt") "Println") [.strLit "hi"] false)]]]⟩

/-- `std` whose `init` panics. -/
def panicProg : Program :=
  ⟨[mainPkg, pkg std "std" [] [initD [.expr (.call (.ident "panic") [.strLit "boom"] false)]]]⟩

/-- `go_builtins`, not a quiet package, with an initializer outside GoCore. -/
def loudProg : Program :=
  ⟨[mainPkg, pkg "martianoff/gala/go_builtins" "go_builtins" [] [varD "c" (.unsupported "reflect")]]⟩

/-- A variable of main, besides a quiet `std`. -/
def mainVarProg : Program :=
  ⟨[mainPkg [varD "z" (.intLit 1)], pkg std "std" [] [varD "a" (.intLit 1)]]⟩

/-- A package outside `initPackages`. -/
def otherProg : Program :=
  ⟨[mainPkg, pkg "example.com/other" "other" [] [varD "a" (.intLit 1)]]⟩

/-- The cell of the global `x` in `s`, if it is poisoned: what poisoned it. -/
def poisonOf (s : St) (x : String) : Option String :=
  match s.globals.get? x >>= (s.cells[·]?) with
  | some (.poison w) => some w
  | _ => none

/-- The report's numbers: `D`, `S` and the state's globals, cells and maps. -/
def numbers (q : Program) : Option (Nat × Nat × Nat × Nat × Nat) :=
  match initReport q with
  | .ok (D, S, σ) => some (D, S, σ.globals.size, σ.cells.size, σ.maps.size)
  | .error _ => none

def why (q : Program) : String :=
  match initReport q with
  | .ok _ => "accepted"
  | .error w => w

-- Accepted, `b` poisoned, `a` not.
#guard (initCheck quietProg 10 10).isSome
#guard numbers quietProg == some (2, 0, 2, 2, 0)
#guard ((initCheck quietProg 2 0).map (poisonOf · s!"{std}.b")) == some (some "reflect")
#guard ((initCheck quietProg 2 0).map (poisonOf · s!"{std}.a")) == some none
-- The same poison at a larger budget, and below the least depth, no acceptance.
#guard poisonOf (initRun quietProg 400 1000).2 s!"{std}.b" == some "reflect"
#guard (initCheck quietProg 1 0).isNone
-- Rejected: printing, a panic, `unsupported` outside a quiet package, a variable of main.
#guard why printProg == "initialization prints"
#guard why panicProg == "initialization does not end ok: panic"
#guard why loudProg == "initialization does not end ok: unsupported reflect"
#guard (why mainVarProg).startsWith "initialization leaves a deferred call, a recover or a global outside"
-- The validator's shape check, with the report.
#guard shapeError quietProg ==
  some s!"the transpiler's Go has packages besides main: [{std}]; init ok D=2 S=0 globals=2 cells=2 maps=0"
#guard shapeError otherProg ==
  some s!"the transpiler's Go has packages besides main and {initPackages}: [example.com/other]"

end Gala.M6.InitInst
