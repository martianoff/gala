/-
  The `validate` executable: M6's translation validator (docs/FORMAL_SEMANTICS.MD, "M6"),
  and the drift check of the Go texts the instances pin. A development and CI tool only.

      validate check <core.json> <gocore.json>

  reads a GALA program's Core JSON (as galaspec does) and the GoCore JSON of the
  transpiler's Go for it, main and the GALA packages it imports, with the runnable files
  of Go's standard library they import (as the differential run exports them), finds the least `K` from 11 to `kCap` at
  which `lowerProgram` accepts the program, and decides `validateFold K p q` there (the
  lowering, with `main`'s top-level constant declarations folded), after rejecting Go that
  is not one file of package main (`Gala.M6.checkFold`); for Go whose other packages are
  `initPackages`, the reason carries the initialization check's verdict (`initNote`). It prints one line: `validated K=<k>` (exit 0, and
  `validateFold_correct` applies to the transpiler's Go at that `K`), `rejected K=<k>: <why>`
  or `not-lowered cap=<kCap>` (exit 1), or `incomplete K=<k>` (exit 3: the derived `==`
  calls the two equal where `progEq` does not, a bug in `progEq`). Exit 2 on a usage or
  input error.

      validate pin <name> <gocore.json>

  reads the GoCore JSON of the transformer's Go for the pinned program `<name>` (as
  `gocorejson` exports it) and checks that each declaration the pin names is in its main
  package, equal to the pinned one; for a pin of a whole file, that the main package's
  declarations and imports are the pinned file's. Exit 0 when they are, 1 when they are
  not (the first difference on stderr), 2 on a usage or input error.

  It lives outside `Gala/`, whose modules the proof check imports all together, so that its
  `main` does not clash with galaspec's.
-/
import Gala.Json
import Gala.GoCore.Json
import Gala.M5.ProgramInst
import Gala.M6.FoldValidate

namespace Gala.Validate

open Gala.GoCore.Full Gala.M5 Gala.M6

/-- What a pin fixes: the whole main package (its files' imports and declarations, in
    order), or some of its function declarations. -/
inductive Pin
  | file (q : Program)
  | decls (ds : List Decl)

/-- The pinned Go texts, by the name the drift check transpiles them under. -/
def pins : List (String × Pin) :=
  [ -- `examples/tco_factorial.gala`, whole: `factQ_eq` says the lowering writes it.
    ("tco_factorial", .file factProgGo),
    -- `sw`, the loop `sw_lowerFun` pins.
    ("sw", .decls [.func "sw" none [] swSig (some swGo)])]

/-- The first difference between the transformer's main package and a pin, if any. -/
def checkPin (q : Program) : Pin → Option String
  | .file p =>
    let got := mainFiles q
    let want := mainFiles p
    if importsOf got != importsOf want then some s!"imports differ: {importsOf got} instead of {importsOf want}"
    else
      let gd := got.flatMap (·.decls)
      let wd := want.flatMap (·.decls)
      if gd.length != wd.length then some s!"{gd.length} declarations instead of {wd.length}"
      else ((gd.zip wd).find? fun (a, b) => a != b).map fun (a, _) => s!"{declName a} differs"
  | .decls ds =>
    let gd := (mainFiles q).flatMap (·.decls)
    ds.findSome? fun d =>
      if gd.contains d then none else some s!"{declName d} is not the pinned one, or missing"

def main (args : List String) : IO UInt32 := do
  match args with
  | ["check", corePath, goPath] =>
    match Gala.Spec.Json.parse (← IO.FS.readFile corePath) with
    | .error e => IO.eprintln s!"validate: {corePath}: {e}"; return 2
    | .ok p =>
      match Gala.GoCore.Full.Json.parseProgram (← IO.FS.readFile goPath) with
      | .error e => IO.eprintln s!"validate: {goPath}: {e}"; return 2
      | .ok q =>
        let (line, code) := checkFold p q
        IO.println line
        return code
  | ["pin", name, path] =>
    let some pin := pins.lookup name
      | IO.eprintln s!"validate: no pin named {name}"; return 2
    let text ← IO.FS.readFile path
    match Gala.GoCore.Full.Json.parseProgram text with
    | .error e => IO.eprintln s!"validate: {path}: {e}"; return 2
    | .ok q =>
      match checkPin q pin with
      | none => IO.println s!"{name}: the transformer's Go is the pinned text"; return 0
      | some why =>
        IO.eprintln s!"validate: {name}: the transformer's Go is no longer the pinned text: {why}"
        return 1
  | _ => IO.eprintln "usage: validate check <core.json> <gocore.json> | validate pin <name> <gocore.json>"; return 2

end Gala.Validate

def main (args : List String) : IO UInt32 :=
  Gala.Validate.main args
