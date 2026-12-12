/-
  # M7: named arguments and constant defaults, pinned

  `resolveArgs` on the calls of `examples/named_args.gala` and
  `examples/default_params.gala`, and the calls it refuses: an argument that is not a
  literal given by name out of order (both arguments print), a named argument to a local
  of the callee's name, and each way galaspec's `argSlots` fails or a parameter is left
  with no default. `funcArgs_resolve` (`Resolve.lean`) is the theorem these instantiate;
  `resolve_run` computes galaspec's run of one reordered call both ways.
-/
import Gala.M5.Call

namespace Gala.M5

open Gala.GoCore.Full

def strArg (t : String) : Spec.Expr := .lit (.str t)
def intArg (n : Int) : Spec.Expr := .lit (.int n)

/-- `describe(name string, age int, role string)`: no defaults. -/
def describeAr : List String × List (Option Spec.Expr) := (["name", "age", "role"], [none, none, none])
/-- `divide(dividend int, divisor int)`. -/
def divideAr : List String × List (Option Spec.Expr) := (["dividend", "divisor"], [none, none])
/-- `greet(name string, greeting string = "Hello", punctuation string = "!")`. -/
def greetAr : List String × List (Option Spec.Expr) :=
  (["name", "greeting", "punctuation"], [none, some (strArg "Hello"), some (strArg "!")])

/-- `show(n)`, a call that prints: not a literal. -/
def showCall (n : Int) : Spec.Expr := .call (.name "show") [intArg n]

/-- **The calls the lowering resolves, and the ones it refuses.** -/
theorem resolve_pins :
    -- `describe(role = "designer", name = "Bob", age = 25)`: reordered (shape B).
    resolveArgs (some describeAr) [.named "role" (strArg "designer"), .named "name" (strArg "Bob"), .named "age" (intArg 25)] =
      some [strArg "Bob", intArg 25, strArg "designer"] ∧
    -- `divide(divisor = 4, dividend = 20)`.
    resolveArgs (some divideAr) [.named "divisor" (intArg 4), .named "dividend" (intArg 20)] = some [intArg 20, intArg 4] ∧
    -- `greet("World")`: both defaults filled (shape A).
    resolveArgs (some greetAr) [strArg "World"] = some [strArg "World", strArg "Hello", strArg "!"] ∧
    -- `greet("World", punctuation = "?")`: the middle default filled (shape B).
    resolveArgs (some greetAr) [strArg "World", .named "punctuation" (strArg "?")] =
      some [strArg "World", strArg "Hello", strArg "?"] ∧
    -- refused: `divide(divisor = show(4), dividend = show(20))`, both arguments print.
    resolveArgs (some divideAr) [.named "divisor" (showCall 4), .named "dividend" (showCall 20)] = none ∧
    -- refused: a parameter named twice.
    resolveArgs (some divideAr) [.named "dividend" (intArg 1), .named "dividend" (intArg 2)] = none ∧
    -- refused: a name that is no parameter.
    resolveArgs (some divideAr) [.named "dividend" (intArg 1), .named "quotient" (intArg 2)] = none ∧
    -- refused: an argument by position after one by name.
    resolveArgs (some divideAr) [.named "dividend" (intArg 1), intArg 2] = none ∧
    -- refused: a parameter left out with no default.
    resolveArgs (some divideAr) [intArg 1] = none ∧
    -- refused: too many arguments.
    resolveArgs (some divideAr) [intArg 1, intArg 2, intArg 3] = none := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;> rfl

/-- **Where galaspec's `argSlots` fails, `resolveArgs` refuses the call.** -/
theorem resolveArgs_argSlots_error {names : List String} {dflts : List (Option Spec.Expr)} {args : List Spec.Expr}
    {e : Spec.Stop} (h : Spec.argSlots names args = .error e) : resolveArgs (some (names, dflts)) args = none := by
  simp [resolveArgs, h]

/-- The signatures of `greet` and `divide`, with their parameters to resolve against. -/
def resolveSg : Sigs :=
  Sigs.ofFn (fun f => if f = "greet" then some ([.str, .str, .str], .str)
      else if f = "divide" then some ([.int, .int], .int) else none)
    (fun f => if f = "greet" then some greetAr else if f = "divide" then some divideAr else none)

/-- **The lowering of resolved calls**: `greet("World", punctuation = "?")` is Go's
    `greet("World", "Hello", "?")`; with a local named `greet` (a function value, which
    takes no named argument) the call is refused; `divide(divisor = show(4), dividend =
    show(20))` is refused. -/
theorem resolve_lower_pins :
    lowerC 11 resolveSg (fun _ => none) (.call (.name "greet") [strArg "World", .named "punctuation" (strArg "?")]) =
      some (.str, .call (.ident "greet") [.strLit "World", .strLit "Hello", .strLit "?"] false) ∧
    lowerC 11 resolveSg (fun x => if x = "greet" then some .int else none)
      (.call (.name "greet") [strArg "World", .named "punctuation" (strArg "?")]) = none ∧
    lowerC 11 resolveSg (fun _ => none) (.call (.name "divide") [.named "divisor" (showCall 4), .named "dividend" (showCall 20)]) =
      none := by
  refine ⟨?_, ?_, ?_⟩ <;> rfl

/-- `describe` as galaspec holds it (its body does not matter to its arguments). -/
def describeF : Spec.Func :=
  { name := "describe", params := [⟨"name", some (.name "string")⟩, ⟨"age", some (.name "int")⟩,
      ⟨"role", some (.name "string")⟩], defaults := [none, none, none], result := some (.name "string"),
    body := .name "name" }

def describeDs : Spec.Decls :=
  { funcs := [("describe", describeF)], structs := [], shorthands := [], sealeds := [], unsupported := [] }

def resolveSt : Spec.St := { locals := [], globals := [], out := "", steps := 10 }

def describeArgs : List Spec.Expr :=
  [.named "role" (strArg "designer"), .named "name" (strArg "Bob"), .named "age" (intArg 25)]

/-- **`funcArgs_resolve` on `describe(role = "designer", name = "Bob", age = 25)`**: its
    hypotheses met, and galaspec's run of both computed: the arguments in parameter order,
    three steps spent either way. -/
theorem resolve_run :
    AgreeF ((Spec.funcArgs describeDs 1 describeF describeArgs).run.run resolveSt)
      ((Spec.evalList describeDs 1 [strArg "Bob", intArg 25, strArg "designer"]).run.run resolveSt) ∧
    (Spec.funcArgs describeDs 1 describeF describeArgs).run.run resolveSt =
      (.ok [.str "Bob", .int 25, .str "designer"], { resolveSt with steps := 7 }) := by
  have htys : ∀ j < describeF.params.length,
      ∃ t, (describeF.params.map (·.type)).getD j none = some (.name t) := fun j hj =>
    match j, hj with
    | 0, _ => ⟨_, rfl⟩
    | 1, _ => ⟨_, rfl⟩
    | 2, _ => ⟨_, rfl⟩
  have hA := funcArgs_resolve describeDs 1 describeF describeArgs [strArg "Bob", intArg 25, strArg "designer"] htys rfl
    resolveSt
  have hE := (evalList_lits describeDs 1 [strArg "Bob", intArg 25, strArg "designer"] resolveSt
    (by simp [strArg, intArg, litArg, minInt_eq, maxInt_eq])).1 ⟨.inl (by omega), by decide⟩
  refine ⟨hA, ?_⟩
  rcases hA.cases with h | ⟨-, h2⟩
  · rw [h, hE]; rfl
  · rw [hE] at h2; cases h2

end Gala.M5
