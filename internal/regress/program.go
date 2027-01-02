// Package regress builds and runs the regression corpus: small GALA programs,
// each with the result it must have (see regression/README.md for the format).
//
// It uses only a gala binary and the Go toolchain, so that a released CLI and
// one built from this tree go through the same code and can be compared.
package regress

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	outputFile = "expected.out"
	metaFile   = "program.json"
)

// Program is one program of the corpus: a directory holding the sources of a
// module, and the result that module must have.
type Program struct {
	Name string
	Dir  string
	// Output is what the program must print, when it must run.
	Output *string
	Meta
}

// Meta is a program's program.json.
type Meta struct {
	// Issues are the issues the program covers.
	Issues []int `json:"issues,omitempty"`
	// Error is a diagnostic code, or a part of a message that has none, that
	// the compiler must reject the program with.
	Error string `json:"error,omitempty"`
	// At is where Error must be reported: "main.gala:13".
	At string `json:"at,omitempty"`
	// Builds is set for a program that must compile and is not run.
	Builds bool `json:"builds,omitempty"`
	// Exit is the exit status the program must end with.
	Exit int `json:"exit,omitempty"`
	// Stderr is a part of what the program must print to stderr.
	Stderr string `json:"stderr,omitempty"`
	// Via is "build" for a program that must go through `gala build` itself
	// (see regression/README.md), and empty for any other.
	Via string `json:"via,omitempty"`
	// Open is set while the program is still wrong.
	Open *Open `json:"open,omitempty"`
}

// Open says which open issue makes a program come out wrong.
type Open struct {
	Issue int `json:"issue"`
	// Symptom is what shows the bug, so that a program that breaks in another
	// way is not taken for it: whole lines of the wrong output, or a part (of
	// at least minErrorSymptom characters) of the error.
	Symptom string `json:"symptom"`
}

var programName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Load reads every program of the corpus in dir, sorted by name. Anything in
// dir that is not a well-formed program is an error, so that none is left out
// unnoticed.
func Load(dir string) ([]Program, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var programs []Program
	var errs []error
	for _, e := range entries {
		p, err := load(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		programs = append(programs, p)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if len(programs) == 0 {
		return nil, fmt.Errorf("no programs in %s", dir)
	}
	return programs, nil
}

func load(dir string) (Program, error) {
	p := Program{Name: filepath.Base(dir), Dir: dir}
	if !programName.MatchString(p.Name) {
		return p, errors.New("a program is a directory named in lower_snake_case")
	}
	if _, err := os.Stat(filepath.Join(dir, "gala.mod")); err == nil {
		return p, errors.New("a program has no gala.mod: the runner writes it")
	}
	if data, err := os.ReadFile(filepath.Join(dir, metaFile)); err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p.Meta); err != nil {
			return p, fmt.Errorf("%s: %w", metaFile, err)
		}
		if dec.More() {
			return p, fmt.Errorf("%s: more than one value", metaFile)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return p, err
	}
	if data, err := os.ReadFile(filepath.Join(dir, outputFile)); err == nil {
		out := normalizeEOL(string(data))
		p.Output = &out
	} else if !errors.Is(err, fs.ErrNotExist) {
		return p, err
	}
	return p, p.validate()
}

func (p Program) validate() error {
	expectations := 0
	for _, set := range []bool{p.Output != nil, p.Error != "", p.Builds} {
		if set {
			expectations++
		}
	}
	switch {
	case expectations != 1:
		return fmt.Errorf(`exactly one of %s, "error" and "builds" must say what the program does`, outputFile)
	case p.At != "" && p.Error == "":
		return errors.New(`"at" needs "error"`)
	case p.Output == nil && (p.Exit != 0 || p.Stderr != ""):
		return fmt.Errorf(`"exit" and "stderr" need %s`, outputFile)
	case p.Via != "" && p.Via != "build":
		return fmt.Errorf(`unknown "via" %q`, p.Via)
	case p.Open != nil && p.Open.Issue <= 0:
		return errors.New(`"open" has no issue number`)
	case p.Open != nil && strings.TrimSpace(p.Open.Symptom) == "":
		return errors.New(`"open" has no symptom`)
	}
	return nil
}

func normalizeEOL(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// Select is the named programs, or all when there are no names.
func Select(all []Program, names []string) ([]Program, error) {
	if len(names) == 0 {
		return all, nil
	}
	var selected []Program
	for n, name := range names {
		i := slices.IndexFunc(all, func(p Program) bool { return p.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("no program %q in the corpus", name)
		}
		if !slices.Contains(names[:n], name) {
			selected = append(selected, all[i])
		}
	}
	return selected, nil
}

// Summary is the line a run ends with.
func Summary(checked []Program, onDisk, problems int, took time.Duration) string {
	open := 0
	for _, p := range checked {
		if p.Open != nil {
			open++
		}
	}
	return fmt.Sprintf("checked %d of %d programs (%d marked as open bugs) in %s: %d problems",
		len(checked), onDisk, open, took.Round(time.Second), problems)
}
