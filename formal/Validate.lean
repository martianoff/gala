/-
  The `validate` executable: ties the Go texts the instances pin to what the transformer
  emits today (M6, docs/FORMAL_SEMANTICS.MD). A development and CI tool only.

      validate pin <name> <gocore.json>

  reads the GoCore JSON of the transformer's Go for the pinned program `<name>` (as
  `gocorejson` exports it) and checks that each declaration the pin names is in its main
  package, equal to the pinned one; for a pin of a whole file, that the main package's
  declarations and imports are the pinned file's. Exit 0 when they are, 1 when they are
  not (the first difference on stderr), 2 on a usage or input error.

  It lives outside `Gala/`, whose modules the proof check imports all together, so that its
  `main` does not clash with galaspec's.
-/
import Gala.GoCore.Json
import Gala.M5.ProgramInst

namespace Gala.Validate

open Gala.GoCore.Full Gala.M5

/-- The main package's files, in the order the document lists them. -/
def mainFiles (q : Program) : List File :=
  ((q.packages.find? (·.name == "main")).map (·.files)).getD []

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

def declName : Decl → String
  | .func n _ _ _ _ => s!"func {n}"
  | .type _ => "type declaration"
  | .value c _ => if c then "const declaration" else "var declaration"
  | .unsupported w => s!"unsupported {w}"

/-- The first difference between the transformer's main package and a pin, if any. -/
def checkPin (q : Program) : Pin → Option String
  | .file p =>
    let got := mainFiles q
    let want := mainFiles p
    let imps := fun (fs : List File) => fs.map fun f => f.imports.map fun i => (i.name, i.path)
    if imps got != imps want then some s!"imports differ: {imps got} instead of {imps want}"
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
  | _ => IO.eprintln "usage: validate pin <name> <gocore.json>"; return 2

end Gala.Validate

def main (args : List String) : IO UInt32 :=
  Gala.Validate.main args
