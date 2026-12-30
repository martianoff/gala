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
	"martianoff/gala/internal/transpiler/genheader"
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
var goProgress = regexp.MustCompile(`^go: (?:downloading|finding|extracting|found|added|upgraded|downgraded|removed|warning:) `)

// goErrorStart matches a line without a position that the go command itself
// reports an error with.
var goErrorStart = regexp.MustCompile(`^(?:go: |package |verifying )`)

// longGoError matches an error whose text goes on in unindented lines: a
// crash of the compiler with its stack trace, or a checksum mismatch.
var longGoError = regexp.MustCompile(`internal compiler error|checksum mismatch|SECURITY ERROR|^panic: |^fatal error: `)

// tooManyErrors is the compiler's note that it stopped reporting. The
// position it comes with is only where it stopped.
const tooManyErrors = "too many errors"

// parseGoErrors reads the errors a go command printed to stderr, one
// diagnostic each. An indented line, or a "note:", continues the error above
// it. An error without a position (a linker or module error) has only a
// message. When no line is known to be an error, every line that may be one
// is: GOFLAGS can make the command print others.
func parseGoErrors(output string) []galaerr.Diagnostic {
	var diags, unsure []galaerr.Diagnostic
	// The list whose last diagnostic an indented line continues; nil after a
	// line that was left out.
	var open *[]galaerr.Diagnostic
	inPackage := false // under a "# pkg" line, which heads a package's errors
	long := false      // in a longGoError
	extend := func(line string) {
		if open != nil {
			(*open)[len(*open)-1].Message += "\n" + strings.TrimSpace(line)
		}
	}
	for line := range strings.Lines(output) {
		line = strings.TrimRight(line, " \t\r\n")
		if line == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' || strings.HasPrefix(line, "note: ") {
			extend(line)
			continue
		}
		if strings.HasPrefix(line, "# ") {
			open, inPackage, long = nil, true, false
			continue
		}
		position := goErrorPosition.FindStringSubmatch(line)
		if long && position == nil {
			extend(line)
			continue
		}
		// With -v in GOFLAGS, the command prints each package's path.
		if goProgress.MatchString(line) || !strings.Contains(line, " ") {
			open = nil
			continue
		}
		d := galaerr.Diagnostic{Severity: "error", Message: line, Source: galaerr.SourceGo}
		if position != nil {
			d.Message = position[4]
			if d.Message != tooManyErrors {
				d.File = position[1]
				d.Line, _ = strconv.Atoi(position[2])
				d.Column, _ = strconv.Atoi(position[3])
			}
		}
		long = longGoError.MatchString(d.Message)
		open = &unsure
		if position != nil || inPackage || long || goErrorStart.MatchString(line) || line == tooManyErrors {
			open = &diags
		}
		*open = append(*open, d)
	}
	if len(diags) == 0 {
		return unsure
	}
	return diags
}

// goErrorFile returns the path on disk of a file a go command named, or the
// name unchanged when it is not found.
func (b *Builder) goErrorFile(name string) string {
	if name == "" || filepath.IsAbs(name) {
		return name
	}
	candidates := b.goFilePaths
	if strings.HasSuffix(name, ".gala") {
		candidates = b.galaFilePaths
	}
	for _, c := range candidates(path.Clean(filepath.ToSlash(name))) {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return name
}

// goFilePaths lists where the Go file name, relative to the workspace, can
// be. One in gen/ is a copy of the project's, unless the transpiler wrote it.
func (b *Builder) goFilePaths(name string) []string {
	paths := []string{filepath.Join(b.workspace.Dir, name)}
	if rel, ok := strings.CutPrefix(name, "gen/"); ok {
		if own := filepath.Join(b.workspace.ProjectDir, rel); !genheader.StaleFile(own) {
			paths = append([]string{own}, paths...)
		}
	}
	return paths
}

// galaFilePaths lists where the .gala file can be that a //line directive
// calls name (see lineFileFor): in the project, in a dependency replaced by a
// local directory, or in the module cache.
func (b *Builder) galaFilePaths(name string) []string {
	var paths []string
	add := func(root, dir string) {
		if root == "" {
			paths = append(paths, filepath.Join(dir, name))
		} else if rel, ok := strings.CutPrefix(name, root+"/"); ok {
			paths = append(paths, filepath.Join(dir, rel))
		}
	}
	add(b.lineFileRoot(), b.workspace.ProjectDir)
	for _, req := range b.galaMod.GalaRequires() {
		dir := b.effectiveDepDir(req)
		add(resolveDepInternalModulePathAt(dir, req), dir)
	}
	return append(paths, filepath.Join(b.config.GalaPkgDir, name))
}
