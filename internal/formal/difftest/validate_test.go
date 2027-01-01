package difftest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseValidate(t *testing.T) {
	tests := []struct {
		name    string
		stdout  string
		code    int
		want    ValidateRecord
		wantErr bool
	}{
		{name: "validated", stdout: "validated K=20\n", code: 0, want: ValidateRecord{Outcome: Validated, K: 20}},
		{name: "validated with std", stdout: "validated K=24: init D=15 S=1\n", code: 0,
			want: ValidateRecord{Outcome: Validated, K: 24, Reason: "init D=15 S=1"}},
		{name: "rejected at K", stdout: "rejected K=11: func main differs\r\n", code: 1,
			want: ValidateRecord{Outcome: ValidateRejected, K: 11, Reason: "func main differs"}},
		{name: "rejected before K", stdout: "rejected: the transpiler's document is not one package\n", code: 1,
			want: ValidateRecord{Outcome: ValidateRejected, Reason: "the transpiler's document is not one package"}},
		{name: "not lowered", stdout: "not-lowered cap=200\n", code: 1,
			want: ValidateRecord{Outcome: NotLowered, Reason: "no K up to 200 lowers it"}},
		{name: "incomplete", stdout: "incomplete K=11\n", code: 3, want: ValidateRecord{Outcome: Incomplete, K: 11}},
		{name: "exit status disagrees", stdout: "validated K=11\n", code: 1, wantErr: true},
		{name: "incomplete must not pass as a rejection", stdout: "incomplete K=11\n", code: 1, wantErr: true},
		{name: "no verdict", stdout: "", code: 2, wantErr: true},
		{name: "unknown verdict", stdout: "maybe K=11\n", code: 0, wantErr: true},
		{name: "bad K", stdout: "validated K=x\n", code: 0, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseValidate(tt.stdout, tt.code)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

// fixedValidator answers every check with one verdict and keeps the GoCore
// document it was given.
type fixedValidator struct {
	rec    ValidateRecord
	gocore []byte
}

func (f *fixedValidator) Check(_, gocore string) (ValidateRecord, error) {
	data, err := os.ReadFile(gocore)
	if err != nil {
		return ValidateRecord{}, err
	}
	f.gocore = data
	return f.rec, nil
}

const helloGo = "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(1)\n}\n"

func TestValidateLane(t *testing.T) {
	type doc struct {
		Packages []struct {
			Path, Name string
			Partial    bool
			Files      []struct{ Name string }
		}
	}
	// A GOROOT with one runnable file of Go's standard library.
	goroot := t.TempDir()
	errorsDir := filepath.Join(goroot, "src", "errors")
	require.NoError(t, os.MkdirAll(errorsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(errorsDir, "errors.go"),
		[]byte("package errors\n\nfunc New(text string) error { return nil }\n"), 0o644))
	stdImportingErrors := map[string]map[string]string{
		"martianoff/gala/std": {"std.go": "package std\n\nimport \"errors\"\n\nvar E = errors.New(\"e\")\n"}}
	tests := []struct {
		name    string
		prog    GoProgram
		paths   []string
		partial []bool
	}{
		{name: "main alone, as main.go", prog: GoProgram{Main: helloGo}, paths: []string{"main"}, partial: []bool{false}},
		{name: "the GALA packages it imports passed on, for the validator to check",
			prog: GoProgram{Main: helloGo, GoRoot: goroot,
				Packages: map[string]map[string]string{"martianoff/gala/std": {"std.go": "package std\n"}}},
			paths: []string{"main", "martianoff/gala/std"}, partial: []bool{false, false}},
		{name: "with the runnable files of Go's standard library they import, as the GoCore lane",
			prog:  GoProgram{Main: helloGo, GoRoot: goroot, Packages: stdImportingErrors},
			paths: []string{"main", "martianoff/gala/std", "errors"}, partial: []bool{false, false, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := &fixedValidator{rec: ValidateRecord{Outcome: ValidateRejected, K: 11, Reason: "r"}}
			got, err := ValidateLane(v, t.TempDir(), "examples/p.gala", "p.json", tt.prog)
			require.NoError(t, err)
			require.Equal(t, v.rec, got, "the validator's verdict is the lane's")
			var d doc
			require.NoError(t, json.Unmarshal(v.gocore, &d))
			var paths []string
			var partial []bool
			for _, p := range d.Packages {
				paths = append(paths, p.Path)
				partial = append(partial, p.Partial)
			}
			require.Equal(t, tt.paths, paths)
			require.Equal(t, tt.partial, partial, "only Go's standard library is partial")
			require.Equal(t, "main", d.Packages[0].Name)
			require.Len(t, d.Packages[0].Files, 1)
			require.Equal(t, "main.go", d.Packages[0].Files[0].Name)
		})
	}
}

func TestCheckValidated(t *testing.T) {
	rec := func(id, outcome string) Record {
		return Record{ID: id, Validate: &ValidateRecord{Outcome: outcome, K: 11}}
	}
	records := []Record{rec("a", Validated), rec("b", Validated), rec("c", ValidateRejected), rec("d", NotLowered)}
	require.Empty(t, CheckValidated([]string{"a", "b"}, records))
	require.Empty(t, CheckValidated([]string{"a"}, []Record{{ID: "a"}}), "a run without the validator checks nothing")

	problems := CheckValidated([]string{"a", "c"}, records)
	require.Len(t, problems, 2, "a set, not a count: c lost and b gained both fail")
	require.Contains(t, problems[0], "c no longer validates")
	require.Contains(t, problems[1], "b now validates")

	problems = CheckValidated([]string{"a", "b"}, append(records, rec("e", Incomplete)))
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], "equality checker (progEq) is incomplete")
}

func TestRenderValidator(t *testing.T) {
	got := RenderValidator([]Record{
		{ID: "a", Validate: &ValidateRecord{Outcome: Validated, K: 20}},
		{ID: "b", Validate: &ValidateRecord{Outcome: ValidateRejected, K: 11, Reason: "func main differs"}},
		{ID: "c", Validate: &ValidateRecord{Outcome: NotLowered}},
		{ID: "d"},
	})
	require.Contains(t, got, "Validated: 1. Rejected: 1. Not lowered at any K up to the cap: 1.")
	require.Contains(t, got, "- `a` (K=20)")
	require.Contains(t, got, "- `b` rejected (K=11): func main differs")
}
