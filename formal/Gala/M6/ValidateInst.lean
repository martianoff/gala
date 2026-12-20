/-
  # M6: the validator on the pinned instances, and its rejections

  `progEq` is not trivially false on what the validator compares (`progEq_refl_*`); the
  pinned `tco_factorial` text validates at `K = 11` (`fact_validates`, so
  `validate_correct` applies to it); and `check` rejects, each with its own reason, a
  transpiler document that imports anything the lowering does not (the GALA `std`
  included), that has a package besides main that is not a `std` holding the excerpt, or more than one
  file. The CI lane runs the
  same `check` on the transpiler's actual output (`formal/Validate.lean`).
-/
import Gala.M6.Validate
import Gala.M5.ProgramInst

namespace Gala.M6

open Gala.GoCore.Full Gala.M5

theorem progEq_refl_fact : progEq factProgGo factProgGo = true := by decide +kernel

theorem progEq_refl_sw : progEq swProg swProg = true := by decide +kernel

/-- **`tco_factorial`'s pinned text validates** at `K = 11`. -/
theorem fact_validates : validate 11 factProg factProgGo = true := by
  rw [validate, fact_lowerProgram, factQ_eq]
  exact progEq_refl_fact

/-- `q` with `i` added to each of its files' imports. -/
def withImport (q : Program) (i : Import) : Program :=
  ⟨q.packages.map fun pk => { pk with files := pk.files.map fun f => { f with imports := f.imports ++ [i] } }⟩

/-- `q` with its first package's first file given twice, under two names. -/
def twoFiles (q : Program) : Program :=
  ⟨q.packages.map fun pk => { pk with files := pk.files.flatMap fun f => [f, { f with name := "extra.go" }] }⟩

#guard check factProg factProgGo == ("validated K=11", 0)
-- The GALA `std` imported where the lowering does not import it.
#guard (check factProg (withImport factProgGo ⟨"", "martianoff/gala/std"⟩)).1.startsWith "rejected K=11: imports differ"
#guard (check factProg (withImport factProgGo ⟨"", "os"⟩)).1.startsWith "rejected K=11: imports differ"
-- Another package besides main: the std route (`StdRouteInst.lean`) refuses a `std`
-- that lacks the excerpt's `Option` and `Tuple`.
#guard (check factProg ⟨factProgGo.packages ++ [stdExcerpt]⟩).1.startsWith
  "rejected K=11: the standard library does not hold the excerpt: [Option, Some, None, Tuple,"
-- A package outside `initPackages`.
#guard (check factProg ⟨factProgGo.packages ++ [{ stdExcerpt with path := "os" }]⟩).1.startsWith
  "rejected K=11: the transpiler's Go has packages besides main and"
-- More than one file.
#guard check factProg (twoFiles factProgGo) ==
  ("rejected K=11: the transpiler's main package is not one file", 1)

end Gala.M6
