package regress

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeProgram(t *testing.T, dir, name string, files map[string]string) {
	t.Helper()
	for file, text := range files {
		path := filepath.Join(dir, name, file)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(text), 0o644))
	}
}

func TestLoadRejectsMalformedPrograms(t *testing.T) {
	tests := []struct {
		name, dir string
		files     map[string]string
		want      string
	}{
		{"no expectation", "p", map[string]string{"main.gala": ""}, "exactly one of"},
		{"two expectations", "p", map[string]string{"expected.out": "", "program.json": `{"builds": true}`}, "exactly one of"},
		{"unknown field", "p", map[string]string{"expected.out": "", "program.json": `{"isues": [1]}`}, "unknown field"},
		{"open without issue", "p", map[string]string{"expected.out": "", "program.json": `{"open": {"symptom": "x"}}`}, "no issue number"},
		{"open without symptom", "p", map[string]string{"expected.out": "", "program.json": `{"open": {"issue": 1}}`}, "no symptom"},
		{"position without error", "p", map[string]string{"expected.out": "", "program.json": `{"at": "main.gala:1"}`}, `needs "error"`},
		{"exit status without output", "p", map[string]string{"program.json": `{"builds": true, "exit": 2}`}, "need expected.out"},
		{"unknown via", "p", map[string]string{"expected.out": "", "program.json": `{"via": "test"}`}, `unknown "via"`},
		{"own gala.mod", "p", map[string]string{"expected.out": "", "gala.mod": "module m"}, "no gala.mod"},
		{"bad name", "My-Program", map[string]string{"expected.out": ""}, "lower_snake_case"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProgram(t, dir, "good", map[string]string{"expected.out": "1\r\n"})
			writeProgram(t, dir, tt.dir, tt.files)
			_, err := Load(dir)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestLoadAnEmptyCorpusFails(t *testing.T) {
	_, err := Load(t.TempDir())
	assert.ErrorContains(t, err, "no programs")
}

func TestSelect(t *testing.T) {
	dir := t.TempDir()
	writeProgram(t, dir, "one", map[string]string{"expected.out": "1\r\n"})
	writeProgram(t, dir, "two", map[string]string{"expected.out": "2"})
	all, err := Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "1\n", *all[0].Output)
	some, err := Select(all, []string{"two", "two"})
	require.NoError(t, err)
	assert.Equal(t, all[1:], some)
	_, err = Select(all, []string{"three"})
	assert.ErrorContains(t, err, `no program "three"`)
}

func printed(s string) Outcome { return Outcome{Ran: true, Stdout: s} }

func TestCheck(t *testing.T) {
	out := "42\n"
	prints := Program{Output: &out}
	panics := Program{Output: &out, Meta: Meta{Exit: 2, Stderr: "out of range"}}
	rejected := Program{Meta: Meta{Error: "GALA-E0112", At: "main.gala:9"}}
	builds := Program{Meta: Meta{Builds: true}}
	open := func(symptom string) Program {
		return Program{Output: &out, Meta: Meta{Open: &Open{Issue: 7, Symptom: symptom}}}
	}
	report := "Error transpiling main.gala: [SemanticError GALA-E0112] main.gala:9:5 no"
	tests := []struct {
		name string
		p    Program
		o    Outcome
		want string // "" when the program is right
	}{
		{"right output", prints, printed("42\n"), ""},
		{"wrong output", prints, printed("3\n"), "must print"},
		{"missing newline", prints, printed("42"), "must print"},
		{"does not compile", prints, Outcome{Rejected: "undefined: E"}, "undefined: E"},
		{"right output, then a failure", prints, Outcome{Ran: true, Stdout: "42\n", Exit: 2}, "exits with status 2"},
		{"hangs", prints, Outcome{Ran: true, Stdout: "42\n", TimedOut: true}, "does not end"},
		{"fails as it must", panics, Outcome{Ran: true, Stdout: "42\n", Exit: 2, Stderr: "panic: index out of range"}, ""},
		{"fails otherwise", panics, Outcome{Ran: true, Stdout: "42\n", Exit: 2, Stderr: "panic: nil"}, "must exit with status 2"},
		{"rejected as it must be", rejected, Outcome{Rejected: report}, ""},
		{"rejected elsewhere", Program{Meta: Meta{Error: "GALA-E0112", At: "main.gala:19"}}, Outcome{Rejected: report}, "at main.gala:19"},
		{"rejected on a line that starts the same", Program{Meta: Meta{Error: "GALA-E0112", At: "main.gala:9"}}, Outcome{Rejected: "GALA-E0112 main.gala:91:5"}, "at main.gala:9"},
		{"accepted", rejected, Outcome{}, "but compiles"},
		{"compiles", builds, Outcome{}, ""},
		{"must compile", builds, Outcome{Rejected: "no"}, "must compile"},
		{"open bug", open("3"), printed("3\n"), ""},
		{"open bug, rejected", open("undefined: E"), Outcome{Rejected: "main.gala:12: undefined: E"}, ""},
		{"open bug, fixed", open("3"), printed("42\n"), "remove \"open\""},
		{"open bug, another value", open("3"), printed("13\n"), "not with \"3\""},
		{"open bug, in the error", open("out of range"), Outcome{Ran: true, Exit: 2, Stderr: "panic: index out of range"}, ""},
		{"open bug, another error", open("3"), Outcome{Rejected: "main.gala:3: no"}, "not with \"3\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.p.Check(tt.o)
			if tt.want == "" {
				assert.Empty(t, got)
			} else {
				assert.Contains(t, got, tt.want)
			}
		})
	}
}

func TestRegression(t *testing.T) {
	rejected := Outcome{Rejected: "no"}
	tests := []struct {
		name         string
		release, now Outcome
		regressed    bool
	}{
		{"same", printed("1"), printed("1"), false},
		{"another output", printed("1"), printed("2"), true},
		{"no longer compiles", printed("1"), rejected, true},
		{"another exit status", printed("1"), Outcome{Ran: true, Stdout: "1", Exit: 2}, true},
		{"another panic text", Outcome{Ran: true, Exit: 2, Stderr: "a 0x1"}, Outcome{Ran: true, Exit: 2, Stderr: "a 0x2"}, false},
		{"compiles now", rejected, printed("1"), false},
		{"rejected by both", rejected, Outcome{Rejected: "other"}, false},
		{"library no longer compiles", Outcome{}, rejected, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.regressed, Regression(tt.release, tt.now) != "")
		})
	}
}
