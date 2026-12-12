package difftest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"martianoff/gala/internal/formal/coreexport"
	"martianoff/gala/internal/formal/coreexport/analyzerhints"
	"martianoff/gala/internal/formal/gala2lean"
	"martianoff/gala/internal/transpiler/fuzz/progrun"
)

// Program is one program to compare.
type Program struct {
	// ID names the program in reports and in known_disagreements.json.
	ID     string
	Source Source
	// Path is the file name the program is exported and transpiled as.
	Path string
	Text string
	// Lib and LibPath are a library package the program imports (its
	// source and import path), as FuzzPrograms generates; "" for none.
	Lib, LibPath string
	// Oracle is what the program must do by a third account — an
	// example's .out file, or the generator's model — or nil for none.
	Oracle *Run
}

// Harness compares programs.
type Harness struct {
	Spec Spec
	// Dir is where the Core JSON documents are written.
	Dir string
	// Lean, when set, runs each program gala2lean translates, the third
	// oracle (Record.Lean).
	Lean LeanRunner
	// GoCore, when set, runs the Go the transformer emitted for each program
	// that compiles, read back by the Go AST exporter, and compares it with
	// `go run` (Record.GoCore).
	GoCore GoCoreRunner
	// Validator, when set, checks the Go the transformer emitted for each
	// program that compiles against the reference lowering of its Core JSON
	// (Record.Validate).
	Validator ValidatorRunner
}

// Check compares one program, and fails tb only for a broken setup: a
// program the exporter cannot export, or a galaspec that breaks its
// contract.
func (h Harness) Check(tb testing.TB, p Program) Record {
	tb.Helper()
	exported, err := coreexport.Export([]coreexport.Source{{Path: p.Path, Text: p.Text}},
		coreexport.Options{LiteralType: analyzerhints.LiteralType})
	if err != nil {
		tb.Fatalf("%s: export: %v", p.ID, err)
	}
	doc, err := coreexport.Marshal(exported)
	if err != nil {
		tb.Fatalf("%s: %v", p.ID, err)
	}
	constructs, err := coreexport.ConstructCounts(exported)
	if err != nil {
		tb.Fatalf("%s: %v", p.ID, err)
	}
	file := filepath.Join(h.Dir, safeName(p.ID)+".json")
	if err := os.WriteFile(file, doc, 0o644); err != nil {
		tb.Fatal(err)
	}
	spec, err := h.Spec.Run(file)
	if err != nil {
		tb.Fatalf("%s: %v", p.ID, err)
	}
	rec := Record{ID: p.ID, Source: p.Source, Constructs: constructs, Spec: spec.Outcome}
	var leanRes *gala2lean.Result
	if h.Lean != nil {
		res, construct, err := translate(exported)
		if err != nil {
			tb.Fatalf("%s: gala2lean: %v", p.ID, err)
		}
		leanRes = res
		rec.Lean = &LeanRecord{Comparison: Comparison{Unsupported, "outside what gala2lean translates: " + construct}, Construct: construct}
	}
	var (
		real   Run
		stderr string
		goProg *GoProgram
	)
	withGo := h.GoCore != nil || h.Validator != nil
	if NeedsReal(spec) || leanRes != nil || withGo {
		real, stderr, goProg = realRun(tb, p, withGo)
	}
	rec.Comparison = Compare(spec, real)
	if h.GoCore != nil && goProg != nil {
		gr, _, err := GoCoreLane(h.GoCore, h.Dir, p.ID, *goProg, real, stderr)
		if err != nil {
			tb.Fatalf("%s: %v", p.ID, err)
		}
		rec.GoCore = &gr
	}
	if h.Validator != nil && goProg != nil {
		vr, err := ValidateLane(h.Validator, h.Dir, p.ID, file, *goProg)
		if err != nil {
			tb.Fatalf("%s: %v", p.ID, err)
		}
		rec.Validate = &vr
	}
	if leanRes != nil {
		lr, err := compareLean(h.Lean, leanRes, spec, real)
		if err != nil {
			tb.Fatalf("%s: %v", p.ID, err)
		}
		rec.Lean = &lr
	}
	// An example's .out holds stdout and stderr together (the example test
	// compares combined output), so it is no oracle for the stdout of a
	// program that also wrote to stderr: its builtin println, say.
	if p.Oracle != nil && (stderr == "" || real.Outcome.Kind != KindOK) {
		rec.Triage = ThreeWay(spec, real, *p.Oracle)
		if rec.Verdict == Disagree && rec.Triage != TriageNone {
			rec.Reason += " [triage: " + string(rec.Triage) + "]"
		}
	}
	return rec
}

// realRun transpiles, builds and runs p with the real toolchain, and returns
// the run, what it wrote to stderr, and, when withGo is set, the Go that ran.
// A program the transpiler or the Go compiler rejects is a KindRejected
// outcome, with no Go.
func realRun(tb testing.TB, p Program, withGo bool) (Run, string, *GoProgram) {
	tb.Helper()
	rejected := func(detail string) (Run, string, *GoProgram) {
		return Run{Outcome: Outcome{Kind: KindRejected, Detail: detail}}, "", nil
	}
	if p.Lib != "" {
		progrun.WriteLibrary(tb, p.LibPath, p.Lib)
	}
	res := progrun.Transpile(tb, p.Text, p.Path)
	switch {
	case res.Panic != nil:
		return rejected("the transpiler panicked")
	case res.Err != nil:
		return rejected("the transpiler rejected it: " + firstLine(res.Err.Error()))
	}
	return RunGo(tb, p.ID, res.Go, withGo)
}

// RunGo builds and runs mainGo, a main package's Go, as realRun runs a
// program's transpiled Go: what it did, its stderr, and, when withGo, its Go
// with every GALA package it imports (nil otherwise, or for a program
// rejected before it ran). id names it in failures.
func RunGo(tb testing.TB, id, mainGo string, withGo bool) (Run, string, *GoProgram) {
	tb.Helper()
	rejected := func(detail string) (Run, string, *GoProgram) {
		return Run{Outcome: Outcome{Kind: KindRejected, Detail: detail}}, "", nil
	}
	// Type-checking loads every GALA package the program imports into the
	// importer, which progrun.Run then writes out as Go.
	imp := progrun.OracleImporter(tb)
	if tc := imp.TypeCheck("main.go", mainGo); tc.Skipped != "" || len(tc.Errors) > 0 {
		return rejected("go type-check: " + firstLine(tc.Skipped+strings.Join(tc.Errors, "\n")))
	}
	out, err := progrun.Run(tb, imp, mainGo)
	if err != nil {
		var build *progrun.Error
		if errors.As(err, &build) {
			return rejected(build.Step + ": " + firstLine(build.Out))
		}
		tb.Fatalf("%s: %v", id, err)
	}
	run := Run{Stdout: out.Stdout, Outcome: GoOutcome(out.ExitCode, out.Stderr, out.TimedOut)}
	if !withGo {
		return run, out.Stderr, nil
	}
	pkgs, err := progrun.ImportedSources(imp, mainGo)
	if err != nil {
		tb.Fatalf("%s: %v", id, err)
	}
	return run, out.Stderr, &GoProgram{Main: mainGo, Packages: pkgs, GoRoot: progrun.GoRoot(tb)}
}

// firstLine is the first line of a diagnostic, past the "# package" header
// go build prints.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "# ") {
			return line
		}
	}
	return ""
}
