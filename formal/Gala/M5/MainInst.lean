/-
  # M5 step 5a1: `main` and `Println` on the transpiler's shape

  The reference lowering `lowerMain` computed on `examples/tco_factorial.gala`'s `main`,
  next to the Go the transpiler emits for it (`gala transpile`, built from master,
  `//line` comments dropped); the order result on it (`fmt.Println`'s arguments are a level
  of their own, converted to `any`: `Body3` with `canonFmt`, and `gc_runs3` leaves `main`
  as written); and `println_correct` pinned with concrete text on both sides
  (`println_inst`, `println_empty` in `Gala/M5/PrintGo.lean`).
-/
import Gala.M5.MainGo
import Gala.M5.LoopInst

namespace Gala.M5

open Gala.GoCore.Full

/-! ## `tco_factorial`

```gala
func factorial(n int, acc int) int = if (n <= 0) acc else factorial(n - 1, n * acc)

func main() {
    Println(factorial(10, 1))
}
```

The transpiler emits for `main` (the file imports `"fmt"`):
```go
func main() {
	fmt.Println(factorial(10, 1))
}
```
-/

def factorialF : Spec.Func :=
  { name := "factorial", params := [iParam "n", iParam "acc"], defaults := [none, none],
    result := some (.name "int"),
    body := .ifExpr (.binary "<=" (.name "n") (.lit (.int 0))) (.name "acc")
      (.call (.name "factorial") [.binary "-" (.name "n") (.lit (.int 1)), .binary "*" (.name "n") (.name "acc")]) }

/-- `main`, as the frontend exports it (`formal/tests/ex_tco_factorial.json`). -/
def factMainF : Spec.Func :=
  { name := "main", params := [], defaults := [], result := none,
    body := .block [.call (.name "Println") [.call (.name "factorial") [.lit (.int 10), .lit (.int 1)]]] }

def factDs : Spec.Decls :=
  { funcs := [("factorial", factorialF), ("main", factMainF)], structs := [], shorthands := [], sealeds := [],
    unsupported := [] }

def factSg : Sigs := Sigs.ofFn (fun f => if f = "factorial" then some ([.int, .int], .int) else none) (progAr factDs)

/-- The Go above, in GoCore. -/
def factMainGo : List Stmt := [printS [.call (.ident "factorial") [.intLit 10, .intLit 1] false]]

/-- **`main`, as the transpiler emits it.** -/
theorem factMain_lowerMain : lowerMain 11 factDs factSg factMainF = some factMainGo := rfl

/-! ## The order: gc's model leaves `main` as written -/

section OrderInstance
open Hoist

def factorialSig : Sig := lowerSigOf [("n", .int), ("acc", .int)] .int

/-- `factorial`'s loop, as the transpiler emits it (spelled out, not computed by the lowering:
    `factQ_eq` compares the two):
```go
func factorial(n int, acc int) int {
	for {
		if n <= 0 {
			return acc
		} else {
			var _tmp_1 int = n - 1
			var _tmp_2 int = n * acc
			n, acc = _tmp_1, _tmp_2
			continue
		}
	}
}
``` -/
def factorialGo : List Stmt :=
  [.for_ none none none
    [.if_ none (.binary "<=" (.ident "n") (.intLit 0)) [.ret [.ident "acc"]]
      (some (.block
        [.decl (.value false [.mk ["_tmp_1"] (some (.ident "int")) [.binary "-" (.ident "n") (.intLit 1)]]),
         .decl (.value false [.mk ["_tmp_2"] (some (.ident "int")) [.binary "*" (.ident "n") (.ident "acc")]]),
         .assign "=" [.ident "n", .ident "acc"] [.ident "_tmp_1", .ident "_tmp_2"],
         .branch "continue"]))]]

/-- **The transpiler's file for `tco_factorial`**: `import "fmt"`, `factorial` and `main`. The CI
    drift check (`formal/Validate.lean`) compares it with what the transpiler emits. -/
def factProgGo : Program :=
  ⟨[⟨"main", "main", false, [⟨"main.go", [⟨"", "fmt"⟩],
    [Decl.func "factorial" none [] factorialSig (some factorialGo),
     Decl.func "main" none [] mainSig (some factMainGo)]⟩]⟩]⟩

theorem factMain_body3 : Body3 factMainGo := by
  simp [Body3, body3Ss, body3S, printS, ccB, ccBs, canonFmt, canon, canonArgs, triggers, mkNode, innerEffect,
    innerPanics, isBoolOp, factMainGo]

theorem factMain_fits : FitsSs (gcScope factProgGo "main" 0 none [] mainSig factMainGo) factMainGo := by
  simp [FitsSs, FitsS, FitsX, FitsE, FitsEs, printS, factMainGo, gcScope, funcScope, changeableName, callKind,
    isType, Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.obj?, Scope.env, nameOwner, singleResult, resultCount,
    Scope.enter, Scope.withIfaces, Scope.bind, Scope.import?, importOf, isFmtFunc, isPkgFunc, fmtFuncs, sigNames,
    mainSig, factorialSig, lowerSigOf, kindName, isTypeObj, isVarObj, buildCtx, buildPkg, factProgGo, Id.run, importName, fieldListNames, Std.HashMap.getD_insert, Std.HashMap.getD_empty, fmt_split, Scope.qualified?, Std.HashMap.get?_eq_getElem?,
    List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb, Std.HashMap.getElem_insert,
    Std.HashMap.getElem?_insert]

/-- **`gc_runs3` on `main`**: GoCore's model of gc's order leaves `fmt.Println(factorial(10, 1))`
    as written. -/
theorem factMain_gc : declAt (Order.gc factProgGo) 0 0 1 = some (.func "main" none [] mainSig (some factMainGo)) :=
  gc_runs3 factProgGo 0 0 1 _ "main" none [] mainSig factMainGo rfl factMain_body3 factMain_fits rfl

/-! A cross-check computed directly (`Order.gc`'s tables are hash maps of strings, which the
kernel cannot evaluate): run, not proved; `factMain_gc` is the proof. -/

#guard declAt (Order.gc factProgGo) 0 0 1 == declAt factProgGo 0 0 1

/-- An operand that may panic before a call, both `fmt.Println`'s: gc's model may evaluate
    the call first, so the statement is not `Body3` (`fmt.Println(x / z, f(x))`). -/
theorem print_div_call_not_body3 :
    body3S (printS [.binary "/" (.ident "x") (.ident "z"), .call (.ident "f") [.ident "x"] false]) = false := by
  simp [body3S, printS, ccB, ccBs, canonFmt, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, isBoolOp,
    isNonzeroLit, PK.differs]

end OrderInstance

end Gala.M5
