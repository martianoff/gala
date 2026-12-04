/-
  # M5: `stdExcerpt` is the standard library the gala CLI embeds

  `stdExcerptJson` is the GoCore JSON the exporter writes for `Immutable`, its `Get` and
  `NewImmutable` in `std`'s `immutable.gen.go` as the gala CLI embeds it (`//std:immutable_go`),
  positions dropped. A Go test (`TestStdExcerpt`, internal/formal/gocoreexport) keeps the text
  equal to the exporter's output for that file; the `#guard` below checks that it decodes to
  `stdExcerpt`'s declarations. A change to `std`, or to the excerpt, fails one of the two.
-/
import Gala.M5.StdExcerpt
import Gala.GoCore.Json

namespace Gala.M5

open Gala.GoCore.Full

def stdExcerptJson : String := r#"{"gocore":2,"packages":[{"files":[{"decls":[{"kind":"type-decl","specs":[{"alias":false,"name":"Immutable","type":{"fields":[{"names":["value"],"tag":"","type":{"kind":"ident","name":"T"}}],"kind":"struct-type"},"typeParams":[{"names":["T"],"tag":"","type":{"kind":"ident","name":"any"}}]}]},{"body":{"kind":"block","stmts":[{"kind":"return","results":[{"kind":"selector","sel":"value","x":{"kind":"ident","name":"i"}}]}]},"kind":"func-decl","name":"Get","recv":{"names":["i"],"tag":"","type":{"indices":[{"kind":"ident","name":"T"}],"kind":"index","x":{"kind":"ident","name":"Immutable"}}},"type":{"kind":"func-type","params":[],"results":[{"names":[],"tag":"","type":{"kind":"ident","name":"T"}}],"variadic":false},"typeParams":[]},{"body":{"kind":"block","stmts":[{"kind":"return","results":[{"elts":[{"key":{"kind":"ident","name":"value"},"kind":"key-value","value":{"kind":"ident","name":"v"}}],"kind":"composite-lit","type":{"indices":[{"kind":"ident","name":"T"}],"kind":"index","x":{"kind":"ident","name":"Immutable"}}}]}]},"kind":"func-decl","name":"NewImmutable","recv":null,"type":{"kind":"func-type","params":[{"names":["v"],"tag":"","type":{"kind":"ident","name":"T"}}],"results":[{"names":[],"tag":"","type":{"indices":[{"kind":"ident","name":"T"}],"kind":"index","x":{"kind":"ident","name":"Immutable"}}}],"variadic":false},"typeParams":[{"names":["T"],"tag":"","type":{"kind":"ident","name":"any"}}]}],"imports":[],"kind":"file","name":"immutable.gen.go"}],"name":"std","path":"martianoff/gala/std"}]}"#

/-- The package, file names, imports and declarations of a program's packages. -/
def pkgShape (p : Package) : String × String × List (String × List (String × String) × List Decl) :=
  (p.path, p.name, p.files.map fun f => (f.name, f.imports.map fun i => (i.name, i.path), f.decls))

#guard match Json.parseProgram stdExcerptJson with
  | .ok p => p.packages.map pkgShape == [pkgShape stdExcerpt]
  | .error _ => false

end Gala.M5
