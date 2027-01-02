package regress

import (
	"fmt"
	"regexp"
	"strings"
)

// Outcome is what became of a program.
type Outcome struct {
	// Rejected is the compiler's report, from gala or from the go command it
	// runs, when the program did not compile.
	Rejected string
	// Ran is set when the program was compiled and run.
	Ran            bool
	Stdout, Stderr string
	Exit           int
	TimedOut       bool
}

// String is the outcome as reports show it.
func (o Outcome) String() string {
	switch {
	case o.Rejected != "":
		return "does not compile:\n" + indent(o.Rejected)
	case !o.Ran:
		return "compiles"
	}
	var b strings.Builder
	if o.TimedOut {
		b.WriteString("does not end; ")
	} else if o.Exit != 0 {
		fmt.Fprintf(&b, "exits with status %d; ", o.Exit)
	}
	b.WriteString("prints:\n" + indent(o.Stdout))
	if o.Stderr != "" {
		b.WriteString("\n  stderr:\n" + indent(o.Stderr))
	}
	return b.String()
}

// indent indents s, cut to a length a report can show.
func indent(s string) string {
	const limit = 4000
	s = strings.TrimRight(s, "\n")
	if len(s) > limit {
		s = s[:limit] + "\n..."
	}
	return "    " + strings.ReplaceAll(s, "\n", "\n    ")
}

// Check compares an outcome with what the program must do, and returns what is
// wrong, or "". For a program marked as an open bug, being right is what is
// wrong: the mark must go.
func (p Program) Check(o Outcome) string {
	problem := p.mismatch(o)
	if p.Open == nil {
		return problem
	}
	switch {
	case problem == "":
		return fmt.Sprintf("comes out right, but is marked as open bug #%d: remove \"open\" from its %s", p.Open.Issue, metaFile)
	case !o.shows(p.Open.Symptom):
		return fmt.Sprintf("is wrong, but not with %q, the symptom of open bug #%d: %s", p.Open.Symptom, p.Open.Issue, problem)
	}
	return ""
}

// minErrorSymptom is the shortest symptom looked for inside an error, where a
// value as short as "3" would match a line number.
const minErrorSymptom = 4

// shows reports whether the outcome has the symptom: whole lines of the
// output, or a part of the error.
func (o Outcome) shows(symptom string) bool {
	if strings.Contains("\n"+o.Stdout+"\n", "\n"+symptom+"\n") {
		return true
	}
	return len(symptom) >= minErrorSymptom && (strings.Contains(o.Rejected, symptom) || strings.Contains(o.Stderr, symptom))
}

func (p Program) mismatch(o Outcome) string {
	switch {
	case p.Error != "":
		if !rejectedWith(o.Rejected, p.Error, p.At) {
			want := fmt.Sprintf("must be rejected with %q", p.Error)
			if p.At != "" {
				want += " at " + p.At
			}
			return want + ", but " + o.String()
		}
	case p.Builds:
		if o.Rejected != "" {
			return "must compile, but " + o.String()
		}
	case o.Rejected != "" || o.TimedOut || o.Stdout != *p.Output || o.Exit != p.Exit || !strings.Contains(o.Stderr, p.Stderr):
		want := "must print:\n" + indent(*p.Output) + "\n"
		if p.Exit != 0 || p.Stderr != "" {
			want = fmt.Sprintf("must exit with status %d, with %q on stderr, and print:\n%s\n", p.Exit, p.Stderr, indent(*p.Output))
		}
		return want + "  but " + o.String()
	}
	return ""
}

// rejectedWith reports whether a line of the report has the message, and the
// position when one is given.
func rejectedWith(report, message, at string) bool {
	for _, line := range strings.Split(report, "\n") {
		if strings.Contains(line, message) && (at == "" || hasPosition(line, at)) {
			return true
		}
	}
	return false
}

func hasPosition(line, at string) bool {
	return regexp.MustCompile(`(^|[^\w.-])` + regexp.QuoteMeta(at) + `(:|\b)`).MatchString(line)
}

// Regression is what became worse, or only different, between a release's
// outcome and the current one, or "". A program the release rejected cannot
// regress, whatever becomes of it now.
func Regression(release, now Outcome) string {
	if release.Rejected != "" || release == now {
		return ""
	}
	if release.Ran && now.Ran && release.Stdout == now.Stdout && release.Exit == now.Exit && release.TimedOut == now.TimedOut {
		return "" // only stderr differs, which holds addresses and goroutine numbers
	}
	return "with the release it " + release.String() + "\n  now it " + now.String()
}
