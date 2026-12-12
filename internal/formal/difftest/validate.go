package difftest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"martianoff/gala/internal/formal/gocoreexport"
)

// The validator lane (docs/FORMAL_SEMANTICS.MD, "M6"): for each program, the
// transpiler's Go from this commit, read back by the Go AST exporter, is compared with the reference lowering of the program's
// Core JSON by formal/Validate.lean (`validate check`). A program it validates
// is one the M5 theorems cover as the transpiler emitted it
// (Gala.M6.validate_correct).

// ValidateEnv is the environment variable that names the validate binary.
const ValidateEnv = "GALA_VALIDATE_BIN"

// ValidateTimeout bounds one validate run.
const ValidateTimeout = 2 * time.Minute

// The validator's verdicts on a program.
const (
	// Validated: the transpiler's Go is the lowering, at K.
	Validated = "validated"
	// ValidateRejected: the lowering accepts the program at K, but the
	// transpiler's Go is not it, or is not a lone main package.
	ValidateRejected = "rejected"
	// NotLowered: no K up to the validator's cap lowers the program.
	NotLowered = "not-lowered"
	// Incomplete: the derived `==` calls the lowering and the transpiler's Go
	// equal where the proved checker (`progEq`) does not, a bug in the
	// checker. It fails the run.
	Incomplete = "incomplete"
)

// ValidatorRunner runs the validator on a Core JSON document and a GoCore
// JSON document; Validator is the real one.
type ValidatorRunner interface {
	Check(core, gocore string) (ValidateRecord, error)
}

// Validator runs the validate binary.
type Validator struct {
	Bin string
}

var _ ValidatorRunner = Validator{}

// ValidateRecord is the validator's verdict on one program.
type ValidateRecord struct {
	// Outcome is one of Validated, ValidateRejected, NotLowered and
	// Incomplete.
	Outcome string
	// K is the least K the lowering accepts the program at; 0 when it does
	// not, or the program was rejected before.
	K int
	// Reason is why a program is rejected or not lowered.
	Reason string
}

// validateExitCodes is validate check's exit status for each outcome.
var validateExitCodes = map[string]int{Validated: 0, ValidateRejected: 1, NotLowered: 1, Incomplete: 3}

// Check runs `validate check core gocore`. The error is for a validate that
// could not run or broke its contract.
func (v Validator) Check(core, gocore string) (ValidateRecord, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ValidateTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, v.Bin, "check", core, gocore)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return ValidateRecord{}, fmt.Errorf("validate did not finish within %s on %s", ValidateTimeout, core)
	}
	code := 0
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		return ValidateRecord{}, fmt.Errorf("running validate (%s): %w", v.Bin, err)
	}
	r, err := ParseValidate(stdout.String(), code)
	if err != nil {
		return ValidateRecord{}, fmt.Errorf("%w\nstderr:\n%s", err, stderr.String())
	}
	return r, nil
}

// ParseValidate reads validate check's verdict line: `validated K=<k>`,
// `rejected K=<k>: <why>`, `rejected: <why>`, `not-lowered cap=<c>` or
// `incomplete K=<k>`.
func ParseValidate(stdout string, exitCode int) (ValidateRecord, error) {
	line := strings.TrimSpace(stdout)
	head, reason, _ := strings.Cut(line, ": ")
	outcome, arg, _ := strings.Cut(head, " ")
	r := ValidateRecord{Outcome: outcome, Reason: reason}
	if k, ok := strings.CutPrefix(arg, "K="); ok {
		n, err := strconv.Atoi(k)
		if err != nil {
			return ValidateRecord{}, fmt.Errorf("validate: bad K in %q", line)
		}
		r.K = n
	}
	if outcome == NotLowered {
		r.Reason = "no K up to " + strings.TrimPrefix(arg, "cap=") + " lowers it"
	}
	want, ok := validateExitCodes[outcome]
	switch {
	case line == "":
		return ValidateRecord{}, errors.New("validate: no verdict line")
	case !ok:
		return ValidateRecord{}, fmt.Errorf("validate: unknown verdict %q", line)
	case want != exitCode:
		return ValidateRecord{}, fmt.Errorf("validate: verdict %s must exit with status %d, got %d", outcome, want, exitCode)
	}
	return r, nil
}

// ValidateLane is a program's validator lane: the transpiler's Go prog, main
// and the GALA packages it imports (the std included), with the runnable files
// of Go's standard library they import (gocoreexport.AddStdlib, as the GoCore
// lane exports them), against the lowering of the Core JSON document at core.
// The validator checks the initialization of every package besides main, and
// rejects Go that is not one file of package main, so a program is never
// validated with a package it runs left out. The error is for an export or a
// validate run that failed.
func ValidateLane(r ValidatorRunner, dir, id, core string, prog GoProgram) (ValidateRecord, error) {
	pkgs, err := gocoreexport.AddStdlib(prog.GoRoot, goSources(prog))
	if err != nil {
		return ValidateRecord{}, fmt.Errorf("Go AST export: %w", err)
	}
	file, err := writeGoCore(filepath.Join(dir, safeName(id)+".validate.gocore.json"), pkgs)
	if err != nil {
		return ValidateRecord{}, fmt.Errorf("Go AST export: %w", err)
	}
	return r.Check(core, file)
}

// ValidatedPrograms is the sorted IDs of the programs the validator validated.
func ValidatedPrograms(records []Record) []string {
	var ids []string
	for _, r := range records {
		if r.Validate != nil && r.Validate.Outcome == Validated {
			ids = append(ids, r.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

// usesValidator reports whether the run used the validator.
func usesValidator(records []Record) bool {
	for _, r := range records {
		if r.Validate != nil {
			return true
		}
	}
	return false
}

// CheckValidated fails for an incomplete equality checker, and unless the
// validated programs are exactly the baseline's: one that stops validating is
// a regression, one that starts must be added, so the set is never a count
// that hides a loss behind a gain.
func CheckValidated(want []string, records []Record) []string {
	if !usesValidator(records) {
		return nil
	}
	var problems []string
	for _, r := range records {
		if r.Validate != nil && r.Validate.Outcome == Incomplete {
			problems = append(problems, fmt.Sprintf("%s: the validator's equality checker (progEq) is incomplete here: "+
				"the derived == calls the lowering equal to the transpiler's Go at K=%d", r.ID, r.Validate.K))
		}
	}
	got := ValidatedPrograms(records)
	for _, id := range want {
		if !slices.Contains(got, id) {
			problems = append(problems, fmt.Sprintf("%s no longer validates: the transpiler's Go is not the lowering", id))
		}
	}
	for _, id := range got {
		if !slices.Contains(want, id) {
			problems = append(problems, fmt.Sprintf("%s now validates: add it to validated_programs in baseline.json", id))
		}
	}
	return problems
}

// RenderValidator is the validator lane's report: each program validated,
// with its K, and each rejected, with the reason; the programs no K lowers
// are counted.
func RenderValidator(records []Record) string {
	var b strings.Builder
	b.WriteString("### Validator (M6): the transpiler's Go against the reference lowering\n\n")
	var validated, rejected []string
	notLowered := 0
	for _, r := range records {
		if r.Validate == nil {
			continue
		}
		switch r.Validate.Outcome {
		case Validated:
			validated = append(validated, fmt.Sprintf("- `%s` (K=%d)", r.ID, r.Validate.K))
		case NotLowered:
			notLowered++
		default:
			at := ""
			if r.Validate.K > 0 {
				at = fmt.Sprintf(" (K=%d)", r.Validate.K)
			}
			rejected = append(rejected, fmt.Sprintf("- `%s` %s%s: %s", r.ID, r.Validate.Outcome, at, r.Validate.Reason))
		}
	}
	fmt.Fprintf(&b, "Validated: %d. Rejected: %d. Not lowered at any K up to the cap: %d.\n\n", len(validated), len(rejected), notLowered)
	if len(validated) > 0 {
		b.WriteString(strings.Join(validated, "\n") + "\n\n")
	}
	if len(rejected) > 0 {
		b.WriteString(strings.Join(rejected, "\n") + "\n")
	}
	return b.String()
}
