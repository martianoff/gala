package build

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"martianoff/gala/galaerr"
)

// runGoReportingErrors runs a `go` command whose output goes to the terminal
// as is. When it fails, the error carries the diagnostics it printed, for
// --json; its text is still that of the failed command.
func (b *Builder) runGoReportingErrors(cmd *exec.Cmd) error {
	var stderr bytes.Buffer
	cmd.Stderr = io.MultiWriter(os.Stderr, &stderr)
	if b.verbose {
		cmd.Stdout = os.Stdout
	}
	err := cmd.Run()
	if err == nil {
		return nil
	}
	diags := parseGoErrors(stderr.String())
	for i := range diags {
		diags[i].File = b.goErrorFile(diags[i].File)
	}
	if len(diags) == 0 {
		return err
	}
	return &galaerr.GoToolError{Err: err, Diagnostics: diags}
}

// goErrorPosition matches what the go tools put before a message: a file,
// which on Windows may start with a drive, a line and maybe a column.
var goErrorPosition = regexp.MustCompile(`^((?:[A-Za-z]:)?[^:]+):([0-9]+):(?:([0-9]+):)? (.*)$`)

// goProgress matches the lines the go command prints as it works, which
// report no error.
var goProgress = regexp.MustCompile(`^go: (downloading|finding|extracting|found|added|upgraded|downgraded|removed|updating|warning:) ?`)

// tooManyErrors is the compiler's note that it stopped reporting. The
// position it comes with is only where it stopped.
const tooManyErrors = "too many errors"

// parseGoErrors reads the errors a go command printed to stderr, one
// diagnostic each. An indented line, or a "note:", continues the error above
// it. A line without a position (a linker or module error) is an error with
// only a message.
func parseGoErrors(output string) []galaerr.Diagnostic {
	var diags []galaerr.Diagnostic
	// Whether the next indented line continues the last diagnostic, and not
	// a line that was left out.
	open := false
	for line := range strings.Lines(output) {
		line = strings.TrimRight(line, " \t\r\n")
		switch {
		case line == "":
			continue
		case line[0] == ' ' || line[0] == '\t' || strings.HasPrefix(line, "note: "):
			if open {
				diags[len(diags)-1].Message += "\n" + strings.TrimSpace(line)
			}
			continue
		case strings.HasPrefix(line, "# ") || goProgress.MatchString(line):
			// "# pkg" heads the errors of a package.
			open = false
			continue
		}
		d := galaerr.Diagnostic{Severity: "error", Message: line, Source: galaerr.SourceGo}
		if m := goErrorPosition.FindStringSubmatch(line); m != nil {
			d.Message = m[4]
			if d.Message != tooManyErrors {
				d.File = m[1]
				d.Line, _ = strconv.Atoi(m[2])
				d.Column, _ = strconv.Atoi(m[3])
			}
		}
		diags = append(diags, d)
		open = true
	}
	return diags
}

// goErrorFile returns the path on disk of a file a go command named, or the
// name unchanged when it is no file of this build. A .gala file of the
// project goes by its module path (see linefile.go); any other relative name
// starts at the workspace, where a Go file of the project is a copy in gen/.
func (b *Builder) goErrorFile(name string) string {
	if name == "" || filepath.IsAbs(name) {
		return name
	}
	slashed := path.Clean(filepath.ToSlash(name))
	var candidates []string
	if root := b.lineFileRoot(); root == "" {
		candidates = append(candidates, filepath.Join(b.workspace.ProjectDir, slashed))
	} else if rel, ok := strings.CutPrefix(slashed, root+"/"); ok {
		candidates = append(candidates, filepath.Join(b.workspace.ProjectDir, rel))
	}
	if rel, ok := strings.CutPrefix(slashed, "gen/"); ok {
		candidates = append(candidates, filepath.Join(b.workspace.ProjectDir, rel))
	}
	candidates = append(candidates, filepath.Join(b.workspace.Dir, slashed))
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return name
}
