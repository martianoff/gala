/-
  # M5: a lowered program's methods, by name

  GoCore's `buildPkg` files each method under the name after the last dot of its key
  `T.m` (`methodsByName`), and gc's model reads the methods of every package by name
  (`Hoist.allMethods`): whether some method is named `m`, whether all of them return one
  value, whether one takes its receiver's address. Both tables are hash maps built by
  folds whose order the kernel cannot compute (the keys are strings), and the per-name
  lists depend on that order; what the fit check reads does not. `mem_allMethods_progOf`
  gives the methods `allMethods` files under a name in a lowered program, as a list
  computed from the program (`methsNamed`), and `allMethods_progOf_reads` what the check
  reads through it. An instance then needs only each key's last segment (`methName`),
  which `split_lit` evaluates.
-/
import Gala.M5.Prog

namespace Gala.M5
open Gala.GoCore.Full

/-- The name `buildPkg` files a method key `T.m` under in `methodsByName`: after the last dot. -/
def methName (k : String) : String := (k.splitOn ".").getLast!

theorem ex_cons {α : Type} {x : α} {l : List α} {p : α → Prop} :
    (∃ y, y ∈ x :: l ∧ p y) ↔ p x ∨ ∃ y, y ∈ l ∧ p y := by
  simp only [List.mem_cons, or_and_right, exists_or, exists_eq_left]

theorem mem_foldl_group (l : List (String × Method)) (acc : Std.HashMap String (List Method)) (k : String)
    (me : Method) :
    me ∈ (l.foldl (fun m x => m.insert (methName x.1) (x.2 :: m.getD (methName x.1) [])) acc).getD k [] ↔
      (∃ x ∈ l, methName x.1 = k ∧ x.2 = me) ∨ me ∈ acc.getD k [] := by
  induction l generalizing acc with
  | nil => simp
  | cons x l ih =>
    rw [List.foldl_cons, ih, Std.HashMap.getD_insert, ex_cons]
    by_cases hx : methName x.1 = k
    · subst hx
      simp only [beq_self_eq_true, ite_true, List.mem_cons, true_and]
      constructor
      · rintro (h | h | h)
        · exact Or.inl (Or.inr h)
        · exact Or.inl (Or.inl h.symm)
        · exact Or.inr h
      · rintro ((h | h) | h)
        · exact Or.inr (Or.inl h.symm)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
    · simp only [beq_iff_eq, hx, ite_false, false_and, false_or]

theorem contains_foldl_group (l : List (String × Method)) (acc : Std.HashMap String (List Method)) (k : String) :
    (l.foldl (fun m x => m.insert (methName x.1) (x.2 :: m.getD (methName x.1) [])) acc).contains k =
      (l.any (fun x => methName x.1 == k) || acc.contains k) := by
  induction l generalizing acc with
  | nil => simp
  | cons x l ih =>
    rw [List.foldl_cons, ih, Std.HashMap.contains_insert, List.any_cons]
    cases l.any (fun x => methName x.1 == k) <;> cases methName x.1 == k <;> simp

/-- The fold `allMethods` runs over one package's `methodsByName`. -/
def mergeStep (acc : Std.HashMap String (List Method)) (x : String × List Method) : Std.HashMap String (List Method) :=
  acc.insert x.1 (x.2 ++ acc.getD x.1 [])

theorem mem_foldl_merge (l : List (String × List Method)) (acc : Std.HashMap String (List Method)) (k : String)
    (me : Method) :
    me ∈ (l.foldl mergeStep acc).getD k [] ↔ (∃ x ∈ l, x.1 = k ∧ me ∈ x.2) ∨ me ∈ acc.getD k [] := by
  induction l generalizing acc with
  | nil => simp
  | cons x l ih =>
    rw [List.foldl_cons, ih, mergeStep, Std.HashMap.getD_insert, ex_cons]
    by_cases hx : x.1 = k
    · subst hx
      simp only [beq_self_eq_true, ite_true, List.mem_append, true_and]
      constructor
      · rintro (h | h | h)
        · exact Or.inl (Or.inr h)
        · exact Or.inl (Or.inl h)
        · exact Or.inr h
      · rintro ((h | h) | h)
        · exact Or.inr (Or.inl h)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
    · simp only [beq_iff_eq, hx, ite_false, false_and, false_or]

theorem contains_foldl_merge (l : List (String × List Method)) (acc : Std.HashMap String (List Method)) (k : String) :
    (l.foldl mergeStep acc).contains k = (l.any (fun x => x.1 == k) || acc.contains k) := by
  induction l generalizing acc with
  | nil => simp
  | cons x l ih =>
    rw [List.foldl_cons, ih, mergeStep, Std.HashMap.contains_insert, List.any_cons]
    cases l.any (fun x => x.1 == k) <;> cases x.1 == k <;> simp

theorem mem_toList_getD {β : Type} (M : Std.HashMap String (List β)) (k : String) (b : β) :
    (∃ x ∈ M.toList, x.1 = k ∧ b ∈ x.2) ↔ b ∈ M.getD k [] := by
  rw [Std.HashMap.getD_eq_getD_getElem?]
  constructor
  · rintro ⟨⟨k', v⟩, hm, rfl, hb⟩
    rw [Std.HashMap.mem_toList_iff_getElem?_eq_some] at hm
    simpa [hm] using hb
  · intro hb
    cases hk : M[k]? with
    | none => simp [hk] at hb
    | some v =>
      refine ⟨(k, v), (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 hk, rfl, ?_⟩
      simpa [hk] using hb

theorem any_toList_contains {β : Type} (M : Std.HashMap String β) (k : String) :
    M.toList.any (fun x => x.1 == k) = M.contains k := by
  rw [Std.HashMap.contains_eq_isSome_getElem?]
  cases hk : M[k]? with
  | none =>
    simp only [Option.isSome_none, List.any_eq_false, beq_iff_eq]
    rintro ⟨k', v⟩ hm rfl
    rw [Std.HashMap.mem_toList_iff_getElem?_eq_some] at hm
    simp [hm] at hk
  | some v =>
    simp only [Option.isSome_some, List.any_eq_true, beq_iff_eq]
    exact ⟨(k, v), (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 hk, rfl⟩

/-- **A method of a package, by name**: what `buildPkg` files under `k` in `methodsByName`
    are the methods whose key's last segment is `k`. -/
theorem mem_methodsByName (names : Std.HashMap String String) (P : Package) (k : String) (me : Method) :
    me ∈ (buildPkg names P).methodsByName.getD k [] ↔
      ∃ key, methName key = k ∧ (buildPkg names P).methods[key]? = some me := by
  have hd : (buildPkg names P).methodsByName =
      (buildPkg names P).methods.toList.foldl (fun m x => m.insert (methName x.1) (x.2 :: m.getD (methName x.1) [])) {} := by
    rw [show (buildPkg names P).methodsByName = (buildPkg names P).methods.fold
      (fun m k me => m.insert (methName k) (me :: m.getD (methName k) [])) {} from rfl, Std.HashMap.fold_eq_foldl_toList]
  rw [hd, mem_foldl_group]
  simp only [Std.HashMap.getD_empty, List.not_mem_nil, or_false]
  constructor
  · rintro ⟨⟨key, v⟩, hm, hk, rfl⟩
    exact ⟨key, hk, (Std.HashMap.mem_toList_iff_getElem?_eq_some).1 hm⟩
  · rintro ⟨key, hk, hm⟩
    exact ⟨(key, me), (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 hm, hk, rfl⟩

theorem contains_methodsByName (names : Std.HashMap String String) (P : Package) (k : String) :
    (buildPkg names P).methodsByName.contains k = true ↔ ∃ me, me ∈ (buildPkg names P).methodsByName.getD k [] := by
  have hd : (buildPkg names P).methodsByName =
      (buildPkg names P).methods.toList.foldl (fun m x => m.insert (methName x.1) (x.2 :: m.getD (methName x.1) [])) {} := by
    rw [show (buildPkg names P).methodsByName = (buildPkg names P).methods.fold
      (fun m k me => m.insert (methName k) (me :: m.getD (methName k) [])) {} from rfl, Std.HashMap.fold_eq_foldl_toList]
  rw [hd, contains_foldl_group]
  simp only [Std.HashMap.contains_empty, Bool.or_false, List.any_eq_true, beq_iff_eq]
  constructor
  · rintro ⟨x, hm, hk⟩
    exact ⟨x.2, (mem_foldl_group _ _ _ _).2 (Or.inl ⟨x, hm, hk, rfl⟩)⟩
  · rintro ⟨me, hme⟩
    rw [mem_foldl_group] at hme
    simp only [Std.HashMap.getD_empty, List.not_mem_nil, or_false] at hme
    obtain ⟨x, hm, hk, -⟩ := hme
    exact ⟨x, hm, hk⟩

theorem allMethods_eq (c : Ctx) :
    Hoist.allMethods c = c.pkgs.toList.foldl (fun acc (p : String × PkgCtx) => p.2.methodsByName.toList.foldl mergeStep acc) {} := by
  unfold Hoist.allMethods
  rw [Std.HashMap.fold_eq_foldl_toList]
  congr 1
  funext acc p
  rw [Std.HashMap.fold_eq_foldl_toList]
  rfl

/-- **The methods `allMethods` files under a name**: those every package files under it. -/
theorem mem_allMethods (c : Ctx) (k : String) (me : Method) :
    me ∈ (Hoist.allMethods c).getD k [] ↔
      ∃ (path : String) (p : PkgCtx), c.pkgs[path]? = some p ∧ me ∈ p.methodsByName.getD k [] := by
  rw [allMethods_eq]
  have key : ∀ (l : List (String × PkgCtx)) (acc : Std.HashMap String (List Method)),
      me ∈ (l.foldl (fun acc (p : String × PkgCtx) => p.2.methodsByName.toList.foldl mergeStep acc) acc).getD k [] ↔
        (∃ x ∈ l, me ∈ x.2.methodsByName.getD k []) ∨ me ∈ acc.getD k [] := by
    intro l
    induction l with
    | nil => simp
    | cons x l ih =>
      intro acc
      rw [List.foldl_cons, ih, mem_foldl_merge, mem_toList_getD, ex_cons]
      constructor
      · rintro (h | h | h)
        · exact Or.inl (Or.inr h)
        · exact Or.inl (Or.inl h)
        · exact Or.inr h
      · rintro ((h | h) | h)
        · exact Or.inr (Or.inl h)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
  rw [key]
  simp only [Std.HashMap.getD_empty, List.not_mem_nil, or_false]
  constructor
  · rintro ⟨⟨path, p⟩, hm, hme⟩
    exact ⟨path, p, (Std.HashMap.mem_toList_iff_getElem?_eq_some).1 hm, hme⟩
  · rintro ⟨path, p, hp, hme⟩
    exact ⟨(path, p), (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 hp, hme⟩

theorem contains_allMethods (c : Ctx)
    (hne : ∀ (path : String) (p : PkgCtx) (k : String), c.pkgs[path]? = some p →
      p.methodsByName.contains k = true → ∃ me, me ∈ p.methodsByName.getD k []) (k : String) :
    (Hoist.allMethods c).contains k = true ↔ ∃ me, me ∈ (Hoist.allMethods c).getD k [] := by
  have key : ∀ (l : List (String × PkgCtx)) (acc : Std.HashMap String (List Method)),
      (l.foldl (fun acc (p : String × PkgCtx) => p.2.methodsByName.toList.foldl mergeStep acc) acc).contains k =
        (l.any (fun x => x.2.methodsByName.contains k) || acc.contains k) := by
    intro l
    induction l with
    | nil => simp
    | cons x l ih =>
      intro acc
      rw [List.foldl_cons, ih, contains_foldl_merge, any_toList_contains, List.any_cons]
      cases l.any (fun x => x.2.methodsByName.contains k) <;> cases x.2.methodsByName.contains k <;> simp
  simp only [mem_allMethods]
  rw [allMethods_eq, key]
  simp only [Std.HashMap.contains_empty, Bool.or_false, List.any_eq_true]
  constructor
  · rintro ⟨⟨path, p⟩, hm, hc⟩
    rw [Std.HashMap.mem_toList_iff_getElem?_eq_some] at hm
    obtain ⟨me, hme⟩ := hne path p k hm hc
    exact ⟨me, path, p, hm, hme⟩
  · rintro ⟨me, path, p, hp, hme⟩
    refine ⟨(path, p), (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 hp, ?_⟩
    rw [Std.HashMap.contains_eq_isSome_getElem?]
    rw [Std.HashMap.getD_eq_getD_getElem?] at hme
    cases h : p.methodsByName[k]? with
    | none => simp [h] at hme
    | some _ => rfl

/-! ### The methods of a lowered program -/

/-- The standard library excerpt's methods, keyed `T.m` as `buildPkg` keys them. -/
def stdMeths (ses : List (String × Cases)) : List (String × Method) :=
  ("Immutable.Get", getMethod) :: if ses.isEmpty then [] else
    [("Some.Apply", someApplyMethod), ("None.Apply", noneApplyMethod), ("Option.isSome", isSomeMethod),
     ("Option.IsDefined", isDefinedMethod)]

theorem buildPkg_std_methods_eq (names : Std.HashMap String String) (ses : List (String × Cases)) :
    (buildPkg names (stdOf ses)).methods = insAll ∅ (stdMeths ses) := by
  have hS : (toString "Some" ++ toString "." ++ toString "Apply") = "Some.Apply" := rfl
  have hN : (toString "None" ++ toString "." ++ toString "Apply") = "None.Apply" := rfl
  have hG : (toString "Immutable" ++ toString "." ++ toString "Get") = "Immutable.Get" := rfl
  have hI : (toString "Option" ++ toString "." ++ toString "isSome") = "Option.isSome" := rfl
  have hD : (toString "Option" ++ toString "." ++ toString "IsDefined") = "Option.IsDefined" := rfl
  unfold stdOf stdMeths
  cases ses.isEmpty <;>
    simp [buildPkg, stdExcerptS, stdExcerpt, stdOptFiles, stdOptionDecls, stdImmFile, stdImmutableDecl, stdGetDecl,
      stdNewImmutableDecl, immSpec, recvBase, immE, optSpec, optCaseSpec, tupleSpec, stdOptTagsDecl, optApplyDecl,
      optMethodDecl, optE, getMethod, someApplyMethod, noneApplyMethod, isSomeMethod, isDefinedMethod, insAll,
      hS, hN, hG, hI, hD]

/-- The methods of a lowered program, keyed `T.m`: each case's `Apply` and `Unapply`, and,
    where `main` imports `std`, its excerpt's. -/
def progMeths (sts : List (String × Fields)) (ses : List (String × Cases)) : List (String × Method) :=
  ses.flatMap (fun x => x.2.flatMap (caseMeths x.1 x.2)) ++ if usesStd sts ses then stdMeths ses else []

/-- The methods of a lowered program named `k`, of whatever type. -/
def methsNamed (sts : List (String × Fields)) (ses : List (String × Cases)) (k : String) : List Method :=
  ((progMeths sts ses).filter (fun x => methName x.1 == k)).map (·.2)

theorem insAll_empty_iff {β : Type} {L : List (String × β)} (hn : (L.map (·.1)).Nodup) {k : String} {v : β} :
    (insAll ∅ L)[k]? = some v ↔ (k, v) ∈ L := by
  refine ⟨fun h => ?_, fun h => insAll_mem hn h ∅⟩
  by_cases hk : ∃ e ∈ L, e.1 = k
  · obtain ⟨⟨k', w⟩, he, rfl⟩ := hk
    rw [insAll_mem hn he] at h
    cases h
    exact he
  · rw [insAll_not_mem (fun e he h' => hk ⟨e, he, h'⟩)] at h
    simp at h

theorem pkgs_progOf (sts : List (String × Fields)) (ses : List (String × Cases))
    (fs : List (String × Sig × List Stmt)) (fmt : Bool) :
    ∃ N : Std.HashMap String String, ∀ (path : String) (p : PkgCtx),
      (buildCtx (progOf sts ses fs fmt)).pkgs[path]? = some p ↔
        (path = "main" ∧ p = buildPkg N (mainPkg sts ses fs fmt)) ∨
          (usesStd sts ses = true ∧ path = stdPath ∧ p = buildPkg N (stdOf ses)) := by
  have hpath : (stdOf ses).path = stdPath := by unfold stdOf; split <;> rfl
  refine ⟨(progOf sts ses fs fmt).packages.foldl (fun m p => m.insert p.path p.name) {}, fun path p => ?_⟩
  have hne : ("main" : String) ≠ stdPath := by decide
  cases hs : usesStd sts ses <;>
    simp [buildCtx, progOf, hs, mainPkg, hpath, Std.HashMap.getElem?_insert]
  · constructor
    · rintro ⟨rfl, rfl⟩; exact ⟨rfl, rfl⟩
    · rintro ⟨rfl, rfl⟩; exact ⟨rfl, rfl⟩
  · by_cases h1 : path = stdPath
    · subst h1; simp [hne.symm]; constructor <;> (intro h; exact h.symm)
    · by_cases h2 : path = "main"
      · subst h2; simp [hne, Ne.symm hne]; constructor <;> (intro h; exact h.symm)
      · simp [Ne.symm h1, Ne.symm h2, h1, h2]

/-- **The methods `allMethods` files under `k` in a lowered program** are `methsNamed k`'s. -/
theorem mem_allMethods_progOf {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool} (h : ∀ d ∈ fs, d.1 ≠ "init")
    (hn : (ses.flatMap fun x => x.2.map (·.1)).Nodup) (k : String) (me : Method) :
    me ∈ (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k [] ↔ me ∈ methsNamed sts ses k := by
  obtain ⟨N, hN⟩ := pkgs_progOf sts ses fs fmt
  have hm := (buildPkg_main N sts ses fs h fmt).2.1
  rw [meths_eq] at hm
  have hstd : ((stdMeths ses).map (·.1)).Nodup := by
    unfold stdMeths; cases ses.isEmpty <;> decide
  rw [mem_allMethods]
  simp only [methsNamed, progMeths, List.mem_map, List.mem_filter, List.mem_append, beq_iff_eq]
  constructor
  · rintro ⟨path, p, hp, hme⟩
    rcases (hN path p).1 hp with ⟨-, rfl⟩ | ⟨hu, -, rfl⟩
    · obtain ⟨key, hk, hp⟩ := (mem_methodsByName _ _ _ _).1 hme
      rw [hm, insAll_empty_iff (meths_nodup hn)] at hp
      exact ⟨(key, me), ⟨Or.inl hp, hk⟩, rfl⟩
    · obtain ⟨key, hk, hp⟩ := (mem_methodsByName _ _ _ _).1 hme
      rw [buildPkg_std_methods_eq, insAll_empty_iff hstd] at hp
      exact ⟨(key, me), ⟨Or.inr (by simp [hu, hp]), hk⟩, rfl⟩
  · rintro ⟨⟨key, me'⟩, ⟨hp | hp, hk⟩, rfl⟩
    · refine ⟨"main", _, (hN _ _).2 (Or.inl ⟨rfl, rfl⟩), (mem_methodsByName _ _ _ _).2 ⟨key, hk, ?_⟩⟩
      rw [hm, insAll_empty_iff (meths_nodup hn)]; exact hp
    · by_cases hu : usesStd sts ses = true
      · simp only [hu, ite_true] at hp
        refine ⟨stdPath, _, (hN _ _).2 (Or.inr ⟨hu, rfl, rfl⟩), (mem_methodsByName _ _ _ _).2 ⟨key, hk, ?_⟩⟩
        rw [buildPkg_std_methods_eq, insAll_empty_iff hstd]; exact hp
      · simp [hu] at hp

theorem contains_allMethods_progOf {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool} (h : ∀ d ∈ fs, d.1 ≠ "init")
    (hn : (ses.flatMap fun x => x.2.map (·.1)).Nodup) (k : String) :
    (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).contains k = !(methsNamed sts ses k).isEmpty := by
  obtain ⟨N, hN⟩ := pkgs_progOf sts ses fs fmt
  have hc := contains_allMethods (buildCtx (progOf sts ses fs fmt)) (by
    intro path p k' hp hk'
    rcases (hN path p).1 hp with ⟨-, rfl⟩ | ⟨-, -, rfl⟩ <;> exact (contains_methodsByName _ _ _).1 hk') k
  simp only [mem_allMethods_progOf h hn] at hc
  cases hk : (methsNamed sts ses k).isEmpty
  · obtain ⟨me, hme⟩ : ∃ me, me ∈ methsNamed sts ses k := by
      cases hl : methsNamed sts ses k with
      | nil => simp [hl] at hk
      | cons me _ => exact ⟨me, by simp⟩
    simpa using hc.2 ⟨me, hme⟩
  · rw [List.isEmpty_iff] at hk
    cases hb : (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).contains k
    · rfl
    · obtain ⟨me, hme⟩ := hc.1 hb
      simp [hk] at hme

/-- **What the fit check reads of a lowered program's methods**, through `methsNamed`:
    whether some method is named `k`, whether all or some of them satisfy a test, and
    `takesAddress`. -/
theorem allMethods_progOf_reads {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool} (h : ∀ d ∈ fs, d.1 ≠ "init")
    (hn : (ses.flatMap fun x => x.2.map (·.1)).Nodup) :
    (∀ k, (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).contains k = !(methsNamed sts ses k).isEmpty) ∧
    (∀ k, ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).isEmpty = (methsNamed sts ses k).isEmpty) ∧
    (∀ k f, ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).all f = (methsNamed sts ses k).all f) ∧
    Hoist.takesAddress (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))) =
      fun called m => (methsNamed sts ses m).any (·.ptr) || (called && (methsNamed sts ses m).isEmpty) := by
  have hmem := mem_allMethods_progOf (fmt := fmt) h hn (fs := fs) (sts := sts)
  have hE : ∀ k, ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).isEmpty =
      (methsNamed sts ses k).isEmpty := by
    intro k
    apply Bool.eq_iff_iff.2
    simp only [List.isEmpty_iff, List.eq_nil_iff_forall_not_mem, hmem]
  have hA : ∀ k (f : Method → Bool), ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).all f =
      (methsNamed sts ses k).all f := by
    intro k f
    apply Bool.eq_iff_iff.2
    simp only [List.all_eq_true, hmem]
  have hY : ∀ k (f : Method → Bool), ((Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD k []).any f =
      (methsNamed sts ses k).any f := by
    intro k f
    apply Bool.eq_iff_iff.2
    simp only [List.any_eq_true, hmem]
  refine ⟨contains_allMethods_progOf h hn, hE, hA, ?_⟩
  funext called m
  unfold Hoist.takesAddress
  have hc := contains_allMethods_progOf (fmt := fmt) (fs := fs) (sts := sts) h hn m
  rw [Std.HashMap.get?_eq_getElem?]
  cases hg : (Hoist.allMethods (buildCtx (progOf sts ses fs fmt)))[m]? with
  | none =>
    rw [Std.HashMap.contains_eq_isSome_getElem?, hg] at hc
    have he : (methsNamed sts ses m).isEmpty = true := by simpa using hc.symm
    have ha : (methsNamed sts ses m).any (·.ptr) = false := by
      rw [List.isEmpty_iff] at he; simp [he]
    simp [he, ha]
  | some l =>
    have hl : (Hoist.allMethods (buildCtx (progOf sts ses fs fmt))).getD m [] = l := by
      rw [Std.HashMap.getD_eq_getD_getElem?, hg]; rfl
    simp only
    rw [← hl, hY, hE]

/-! ## The struct fields of a lowered program -/

/-- The field names a package-level object declares: a struct type's. -/
def objFields : Obj → List String
  | .type _ (.mk _ _ _ (.structType fs)) => fs.flatMap fun | .mk ns _ => ns
  | _ => []

theorem mem_foldl_insertSet (ns : List String) (a : Std.HashSet String) (x : String) :
    x ∈ ns.foldl (·.insert ·) a ↔ x ∈ ns ∨ x ∈ a := by
  induction ns generalizing a with
  | nil => simp
  | cons n ns ih =>
    rw [List.foldl_cons, ih, Std.HashSet.mem_insert, beq_iff_eq, List.mem_cons]
    constructor
    · rintro (h | rfl | h)
      · exact Or.inl (Or.inr h)
      · exact Or.inl (Or.inl rfl)
      · exact Or.inr h
    · rintro ((rfl | h) | h)
      · exact Or.inr (Or.inl rfl)
      · exact Or.inl h
      · exact Or.inr (Or.inr h)

/-- The step `structFields` takes for one object. -/
def fieldStep (acc : Std.HashSet String) (o : Obj) : Std.HashSet String :=
  match o with
  | .type _ (.mk _ _ _ (.structType fs)) => fs.foldl (fun a f => match f with
      | .mk ns _ => ns.foldl (·.insert ·) a) acc
  | _ => acc

theorem mem_fieldStep (acc : Std.HashSet String) (o : Obj) (x : String) :
    x ∈ fieldStep acc o ↔ x ∈ objFields o ∨ x ∈ acc := by
  have key : ∀ (fs : List Field) (a : Std.HashSet String),
      x ∈ fs.foldl (fun a f => match f with | .mk ns _ => ns.foldl (·.insert ·) a) a ↔
        x ∈ (fs.flatMap fun | .mk ns _ => ns) ∨ x ∈ a := by
    intro fs
    induction fs with
    | nil => simp
    | cons f fs ih =>
      intro a
      obtain ⟨ns, t⟩ := f
      rw [List.foldl_cons, ih, mem_foldl_insertSet, List.flatMap_cons, List.mem_append]
      constructor
      · rintro (h | h | h)
        · exact Or.inl (Or.inr h)
        · exact Or.inl (Or.inl h)
        · exact Or.inr h
      · rintro ((h | h) | h)
        · exact Or.inr (Or.inl h)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
  unfold fieldStep objFields
  split
  · exact key _ _
  · simp

theorem structFields_eq (c : Ctx) :
    Hoist.structFields c =
      c.pkgs.toList.foldl (fun acc (p : String × PkgCtx) => p.2.objs.toList.foldl (fun acc b => fieldStep acc b.2) acc) {} := by
  unfold Hoist.structFields
  rw [Std.HashMap.fold_eq_foldl_toList]
  congr 1
  funext acc p
  rw [Std.HashMap.fold_eq_foldl_toList]
  rfl

/-- **The struct fields of a program**: those some package-level object declares. -/
theorem mem_structFields (c : Ctx) (x : String) :
    x ∈ Hoist.structFields c ↔
      ∃ (path : String) (p : PkgCtx) (n : String) (o : Obj), c.pkgs[path]? = some p ∧ p.objs[n]? = some o ∧
        x ∈ objFields o := by
  have inner : ∀ (l : List (String × Obj)) (acc : Std.HashSet String),
      x ∈ l.foldl (fun acc b => fieldStep acc b.2) acc ↔ (∃ e ∈ l, x ∈ objFields e.2) ∨ x ∈ acc := by
    intro l
    induction l with
    | nil => simp
    | cons e l ih =>
      intro acc
      rw [List.foldl_cons, ih, mem_fieldStep, ex_cons]
      constructor
      · rintro (h | h | h)
        · exact Or.inl (Or.inr h)
        · exact Or.inl (Or.inl h)
        · exact Or.inr h
      · rintro ((h | h) | h)
        · exact Or.inr (Or.inl h)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
  have outer : ∀ (l : List (String × PkgCtx)) (acc : Std.HashSet String),
      x ∈ l.foldl (fun acc (p : String × PkgCtx) => p.2.objs.toList.foldl (fun acc b => fieldStep acc b.2) acc) acc ↔
        (∃ q ∈ l, ∃ e ∈ q.2.objs.toList, x ∈ objFields e.2) ∨ x ∈ acc := by
    intro l
    induction l with
    | nil => simp
    | cons q l ih =>
      intro acc
      rw [List.foldl_cons, ih, inner, ex_cons]
      constructor
      · rintro (h | h | h)
        · exact Or.inl (Or.inr h)
        · exact Or.inl (Or.inl h)
        · exact Or.inr h
      · rintro ((h | h) | h)
        · exact Or.inr (Or.inl h)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
  rw [structFields_eq, outer]
  simp only [Std.HashSet.not_mem_empty, or_false]
  constructor
  · rintro ⟨⟨path, p⟩, hp, ⟨n, o⟩, ho, hx⟩
    exact ⟨path, p, n, o, (Std.HashMap.mem_toList_iff_getElem?_eq_some).1 hp,
      (Std.HashMap.mem_toList_iff_getElem?_eq_some).1 ho, hx⟩
  · rintro ⟨path, p, n, o, hp, ho, hx⟩
    exact ⟨(path, p), (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 hp, (n, o),
      (Std.HashMap.mem_toList_iff_getElem?_eq_some).2 ho, hx⟩

/-- The field names the standard library excerpt's types declare. -/
def stdFieldNames : List String := ["value", "Value", "_variant", "V1", "V2"]

theorem std_objFields (names : Std.HashMap String String) (ses : List (String × Cases)) {n : String} {o : Obj}
    (h : (buildPkg names (stdOf ses)).objs[n]? = some o) : ∀ x ∈ objFields o, x ∈ stdFieldNames := by
  unfold stdOf at h
  split at h <;>
    simp [buildPkg, stdExcerptS, stdExcerpt, stdOptFiles, stdOptionDecls, stdImmFile, stdImmutableDecl, stdGetDecl,
      stdNewImmutableDecl, immSpec, recvBase, immE, optSpec, optCaseSpec, tupleSpec, stdOptTagsDecl, optApplyDecl,
      optMethodDecl, optE, Std.HashMap.getElem?_insert] at h <;>
    (repeat' split at h) <;> (try simp at h) <;> (try subst h) <;> simp [objFields, stdFieldNames]

/-- **The struct fields of a lowered program** are among those `main`'s declarations and the
    standard library's excerpt declare. -/
theorem structFields_progOf {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool} (h : ∀ d ∈ fs, d.1 ≠ "init") {x : String}
    (hx : x ∈ Hoist.structFields (buildCtx (progOf sts ses fs fmt))) :
    x ∈ ((mainDecls sts ses fs).flatMap dEntries).flatMap (fun e => objFields e.2) ∨ x ∈ stdFieldNames := by
  obtain ⟨N, hN⟩ := pkgs_progOf sts ses fs fmt
  obtain ⟨path, p, n, o, hp, ho, hxo⟩ := (mem_structFields _ _).1 hx
  rcases (hN path p).1 hp with ⟨-, rfl⟩ | ⟨-, -, rfl⟩
  · rw [(buildPkg_main N sts ses fs h fmt).1] at ho
    rcases insAll_val ∅ ho with h0 | ⟨e, he, rfl⟩
    · simp at h0
    · exact Or.inl (List.mem_flatMap.2 ⟨e, he, hxo⟩)
  · exact Or.inr (std_objFields N ses ho x hxo)

/-! ## The fit check of a lowered program, with its tables read through the program -/

/-- `fitsAll` with the program's struct fields `F` and methods `M` given: the scope
    `gcScope` builds, over these tables. -/
def fitsAllIn (M : Std.HashMap String (List Method)) (F : Std.HashSet String) (sts : List (String × Fields))
    (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt)) (fmt : Bool := false) : Bool :=
  let c := buildCtx (progOf sts ses fs fmt)
  let fits (pkg : String) (fi : Nat) (recv : Option Field) (sig : Sig) (body : List Stmt) : Bool :=
    body3Ss body && fitsSs (Hoist.funcScope c F M pkg fi recv [] sig body) body
  (fs.all fun d => fitsSs (Hoist.funcScope c F M "main" 0 none [] d.2.1 d.2.2) d.2.2) &&
    (ses.all fun x => x.2.all fun c =>
      fits "main" 0 (some (.mk ["_"] (.ident c.1))) (applyMethod 0 x.1 c.1 x.2 c.2.2).sig (applyBody x.1 c.1 c.2.2) &&
      fits "main" 0 (some (.mk ["_"] (.ident c.1))) (unapplySig x.1 c.2.2) (unapplyBody x.1 c.1 c.2.2)) &&
    (ses.isEmpty || fits stdPath 1 (optRecv "Some") someApplySig someApplyBody &&
      fits stdPath 1 (optRecv "None") noneApplySig noneApplyBody &&
      fits stdPath 1 (optSelf "s") boolSig isSomeBody &&
      fits stdPath 1 (optSelf "o") boolSig isDefinedBody)

/-- The field names a lowered program's types may declare: `main`'s and the standard
    library excerpt's. -/
def progFields (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt)) (sts : List (String × Fields)) :
    List String :=
  ((mainDecls sts ses fs).flatMap dEntries).flatMap (fun e => objFields e.2) ++ stdFieldNames

/-- **The fit check of a lowered program**, from its evaluation over any tables that agree
    with the program's on what the check reads: the methods named `k` are `methsNamed k`'s
    (`allMethods_progOf_reads`), and no struct field is named outside `progFields`
    (`structFields_progOf`). An instance evaluates the check with the tables abstract, so
    that only the method keys' last segments are computed. -/
theorem fitsAll_of {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} {fmt : Bool} (h : ∀ d ∈ fs, d.1 ≠ "init")
    (hn : (ses.flatMap fun x => x.2.map (·.1)).Nodup)
    (hfit : ∀ (M : Std.HashMap String (List Method)) (F : Std.HashSet String),
      (∀ k, M.contains k = !(methsNamed sts ses k).isEmpty) →
      (∀ k, (M.getD k []).isEmpty = (methsNamed sts ses k).isEmpty) →
      (∀ k f, (M.getD k []).all f = (methsNamed sts ses k).all f) →
      Hoist.takesAddress M = (fun called m => (methsNamed sts ses m).any (·.ptr) || (called && (methsNamed sts ses m).isEmpty)) →
      (∀ x, x ∉ progFields ses fs sts → x ∉ F) →
      fitsAllIn M F sts ses fs fmt = true) :
    fitsAll sts ses fs fmt = true := by
  obtain ⟨hC, hE, hA, hT⟩ := allMethods_progOf_reads (fmt := fmt) h hn (sts := sts)
  refine hfit _ _ hC hE hA hT fun x hx hF => hx ?_
  rcases structFields_progOf h hF with h1 | h1
  · exact List.mem_append_left _ h1
  · exact List.mem_append_right _ h1

/-! ### The keys an instance reads -/

theorem applyKey_eq (C : String) : applyKey C = C ++ "." ++ "Apply" := rfl
theorem unapplyKey_eq (C : String) : unapplyKey C = C ++ "." ++ "Unapply" := rfl

/-- The standard library excerpt's methods, by name: its keys' last segments. -/
theorem methName_get : methName "Immutable.Get" = "Get" := by unfold methName; split_lit
theorem methName_someApply : methName "Some.Apply" = "Apply" := by unfold methName; split_lit
theorem methName_noneApply : methName "None.Apply" = "Apply" := by unfold methName; split_lit
theorem methName_isSome : methName "Option.isSome" = "isSome" := by unfold methName; split_lit
theorem methName_isDefined : methName "Option.IsDefined" = "IsDefined" := by unfold methName; split_lit

/-- Evaluates `fitsAllIn` for a concrete program (`fitsAll_of`'s goal), given its own
    definitions and its method keys' last segments (`methName`, by `split_lit`). -/
syntax "fits_eval" " [" Lean.Parser.Tactic.simpLemma,* "]" : tactic

open Hoist in
macro_rules
  | `(tactic| fits_eval [$xs,*]) => `(tactic| simp [$xs,*, fitsAllIn, fitsSs, fitsS, fitsE, fitsEs, fitsOS, fitsX, isCallKind,
      fieldListNames, changeableName, Hoist.callKind, Hoist.isType, Hoist.singleResult, Hoist.methodsSingle,
      Hoist.isMethodSel, Hoist.isIfaceType, Hoist.funcScope, Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.env, Scope.import?,
      Scope.qualified?, Scope.obj?, Scope.enter, Scope.withIfaces, Scope.bind, sigNames, lowerSigOf, kindName, chSs, chS,
      chE, chEs, chOS, chOE, chSpecs, isVarObj, buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, Id.run,
      List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb, Std.HashMap.getElem?_insert,
      isTypeObj, resultCount, beq_iff_eq, Std.HashMap.get?_eq_getElem?, Std.HashMap.contains_insert, Option.bind_some,
      stdOf, stdExcerpt, stdExcerptS, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase,
      immE, newImmSel, stdOptFiles, stdOptionDecls, optSpec, optCaseSpec, tupleSpec, stdOptTagsDecl, optApplyDecl,
      optMethodDecl, optE, isPkgFunc, isFmtFunc, importOf, importName, stdImport, rootName, newImmSig, getSig, stdPath,
      Std.HashMap.getD_insert, Std.HashMap.getElem_insert, immSelE, getMethod, methsNamed, progMeths, stdMeths,
      caseMeths, applyKey_eq, unapplyKey_eq, methName_get, methName_someApply, methName_noneApply, methName_isSome,
      methName_isDefined, applyBody, applyElts, unapplyBody, unapplySig, applyMethod, unapplyMethod, isCaseE, optCallee,
      payload, payloadE, unapplyResE, someApplyBody, noneApplyBody, isSomeBody, isDefinedBody, optRecv, optSelf, someApplySig,
      noneApplySig, boolSig, tagName, someApplyMethod, noneApplyMethod, isSomeMethod, isDefinedMethod, applyCallee,
      sealedDecls, sealedTypeDecl, tagsDecl, caseDecls, caseTypeDecl, applyDecl, unapplyDecl, tagSpec, flKinds, bkE,
      stdSel, vGet, sealedSpecs, slotsOf, addSlots, body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps,
      methodRecv, triggers, mkNode, innerEffect, innerPanics, isNonzeroLit, isLit, selT, isIdentE, nameOwner, afterS,
      declExpr?, declVar?, declaredBy, isBuiltinPanic, universeType?, IntKind.ofName?])

end Gala.M5
