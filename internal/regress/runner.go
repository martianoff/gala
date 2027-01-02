package regress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"martianoff/gala/internal/goexport"
	"martianoff/gala/internal/transpiler/genheader"
)

const (
	// appModule is the module path every program of the corpus is written
	// under. Its generated Go is built under genModule/<name> instead, so
	// that one `go build` takes them all.
	appModule = "example.com/app"
	genModule = "corpus.test"

	runTimeout   = time.Minute
	buildTimeout = 10 * time.Minute
)

// Config is how to build and run programs.
type Config struct {
	// Gala is the gala binary under test.
	Gala string
	// GoRoot is the Go SDK to compile with.
	GoRoot string
	// GoCache is the Go build cache; the go command's own when empty.
	GoCache string
	// Work is an empty directory to work in.
	Work string
	// Workers is how many gala processes transpile; 0 chooses.
	Workers int
}

// Runner builds and runs programs with one gala binary.
type Runner struct {
	cfg   Config
	gobin string
	work  string
	env   []string
}

// NewRunner returns a runner. It gives gala a home of its own, so the standard
// library is the one in the binary.
func NewRunner(cfg Config) (*Runner, error) {
	r := &Runner{cfg: cfg}
	var err error
	if r.work, err = filepath.Abs(cfg.Work); err != nil {
		return nil, err
	}
	// Paths in reports are compared with this directory's.
	if r.work, err = filepath.EvalSymlinks(r.work); err != nil {
		return nil, err
	}
	if r.gobin, err = exec.LookPath(filepath.Join(cfg.GoRoot, "bin", "go")); err != nil {
		return nil, fmt.Errorf("no Go SDK in %q: %w", cfg.GoRoot, err)
	}
	r.env = append(os.Environ(),
		"GALA_HOME="+filepath.Join(r.work, "home"),
		"GOROOT="+cfg.GoRoot,
		"PATH="+filepath.Join(cfg.GoRoot, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GOENV=off",
		"GOFLAGS=-trimpath", // as gala build
		"GOTOOLCHAIN=local",
		"GOPROXY=off", // a program needs std alone
		"GOWORK=off",
		"CGO_ENABLED=0",
	)
	if cfg.GoCache != "" {
		r.env = append(r.env, "GOCACHE="+cfg.GoCache)
	}
	for _, dir := range []string{"src", "gen", "bin", "home"} {
		if err := os.MkdirAll(filepath.Join(r.work, dir), 0o755); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *Runner) src(p Program) string { return filepath.Join(r.work, "src", p.Name) }
func (r *Runner) gen(p Program) string { return filepath.Join(r.work, "gen", p.Name) }
func (r *Runner) bin(p Program) string {
	bin := filepath.Join(r.work, "bin", p.Name)
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	return bin
}

// Run builds and runs the programs, and returns an outcome for each. The error
// is for a run that could not be made, never for a program.
func (r *Runner) Run(programs []Program) (map[string]Outcome, error) {
	outcomes := map[string]Outcome{}
	var fast, viaBuild []Program
	for _, p := range programs {
		if err := r.stage(p); err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		if p.Via == "build" {
			viaBuild = append(viaBuild, p)
		} else {
			fast = append(fast, p)
		}
	}
	// accepted records the rejected programs' outcomes and returns the others.
	accepted := func(programs []Program, rejected map[string]string) []Program {
		return slices.DeleteFunc(programs, func(p Program) bool {
			report, bad := rejected[p.Name]
			if bad {
				outcomes[p.Name] = Outcome{Rejected: report}
			}
			return bad
		})
	}

	if len(fast) > 0 {
		rejected, err := r.transpileAll(fast)
		if err != nil {
			return nil, err
		}
		fast = accepted(fast, rejected)
	}
	if len(fast) > 0 {
		rejected, err := r.goBuild(fast)
		if err != nil {
			return nil, err
		}
		fast = accepted(fast, rejected)
	}
	// Last, as the Go build cache is warm now.
	rejected, err := each(viaBuild, max(1, runtime.NumCPU()/2), r.galaBuild)
	if err != nil {
		return nil, err
	}
	viaBuild = accepted(viaBuild, nonEmpty(rejected))

	ran, err := each(append(fast, viaBuild...), runtime.NumCPU(), r.run)
	if err != nil {
		return nil, err
	}
	maps.Copy(outcomes, ran)
	if len(outcomes) != len(programs) {
		return nil, fmt.Errorf("%d outcomes for %d programs", len(outcomes), len(programs))
	}
	return outcomes, nil
}

// each calls do for every program, at most n at a time, and returns the results
// by program name.
func each[T any](programs []Program, n int, do func(Program) (T, error)) (map[string]T, error) {
	results := make([]T, len(programs))
	errs := make([]error, len(programs))
	slots := make(chan struct{}, n)
	var wg sync.WaitGroup
	for i, p := range programs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			var err error
			if results[i], err = do(p); err != nil {
				errs[i] = fmt.Errorf("%s: %w", p.Name, err)
			}
		}()
	}
	wg.Wait()
	byName := map[string]T{}
	for i, p := range programs {
		byName[p.Name] = results[i]
	}
	return byName, errors.Join(errs...)
}

// nonEmpty is the reports that say something: an empty one is a success.
func nonEmpty(reports map[string]string) map[string]string {
	maps.DeleteFunc(reports, func(_, report string) bool { return report == "" })
	return reports
}

// stage copies the program's module to src, and its hand-written files to gen.
func (r *Runner) stage(p Program) error {
	err := filepath.WalkDir(p.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(p.Dir, path)
		if err != nil || rel == outputFile || rel == metaFile {
			return err
		}
		// Under Bazel, every file may be a symlink to the source tree.
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(r.src(p), rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(r.src(p), rel), data, 0o644); err != nil {
			return err
		}
		if p.Via == "build" || strings.HasSuffix(rel, ".gala") {
			return nil
		}
		if strings.HasSuffix(rel, ".go") {
			if data, err = remap(rel, data, p); err != nil {
				return err
			}
		}
		dst := filepath.Join(r.gen(p), rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(r.src(p), "gala.mod"), []byte("module "+appModule+"\n"), 0o644)
}

// remap has a Go file of the program import its own packages where they are
// built.
func remap(name string, src []byte, p Program) ([]byte, error) {
	return goexport.RemapImports(name, src, map[string]string{appModule: genModule + "/" + p.Name})
}

// clean makes a report the same on every machine: the program's files are
// named relative to its root, with forward slashes, and each syntax error
// carries its file, as every other error does.
func (r *Runner) clean(report, root string) string {
	report = normalizeEOL(report)
	for _, sep := range []string{string(filepath.Separator), "/"} {
		report = strings.ReplaceAll(report, root+sep, "")
		report = strings.ReplaceAll(report, filepath.ToSlash(root)+sep, "")
		// The go command names files relative to where it runs (gen).
		report = strings.ReplaceAll(report, ".."+sep+"src"+sep+filepath.Base(root)+sep, "")
	}
	return syntaxError.ReplaceAllString(report, "Error transpiling $1: [SyntaxError] $1:$2")
}

var syntaxError = regexp.MustCompile(`(?m)^Error transpiling (\S+): \[SyntaxError\] line (\d+)`)

// transpileAll transpiles the staged programs with a few gala processes, and
// returns the compiler's report for each that it rejects.
func (r *Runner) transpileAll(programs []Program) (map[string]string, error) {
	n := r.cfg.Workers
	if n <= 0 {
		// Each process loads the standard library first, so a few programs
		// are not worth another one.
		n = min(runtime.NumCPU(), 4, 1+len(programs)/25)
	}
	workers := make(chan *galaWorker, n)
	for range n {
		workers <- nil // started when it is needed
	}
	reports, err := each(programs, n, func(p Program) (string, error) {
		w := <-workers
		defer func() { workers <- w }()
		packages, err := galaPackages(r.src(p))
		if err != nil {
			return "", err
		}
		if w == nil {
			if w, err = r.startWorker(); err != nil {
				return "", fmt.Errorf("starting %s: %w", r.cfg.Gala, err)
			}
		}
		report, err := w.transpile(p, packages)
		if err != nil {
			// The program took the process down: that is its outcome, and the
			// next program gets a new process.
			w = nil
			return err.Error(), nil
		}
		return report, nil
	})
	for range n {
		if w := <-workers; w != nil {
			w.stop()
		}
	}
	if err != nil {
		return nil, err
	}
	rejected := nonEmpty(reports)
	for _, p := range programs {
		if _, bad := rejected[p.Name]; !bad {
			if err := r.remapGenerated(p); err != nil {
				return nil, fmt.Errorf("%s: %w", p.Name, err)
			}
		}
	}
	return rejected, nil
}

// remapGenerated rewrites the imports of the program's generated Go.
func (r *Runner) remapGenerated(p Program) error {
	packages, err := galaPackages(r.src(p))
	if err != nil {
		return err
	}
	for _, file := range slices.Concat(packages...) {
		path := filepath.Join(r.gen(p), genheader.OutputName(file))
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if src, err = remap(path, src, p); err != nil {
			return err
		}
		if err := os.WriteFile(path, src, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// writeGoMod writes the go.mod the programs are built under: it takes each
// package of the standard library from gala's home, as gala build's does.
func (r *Runner) writeGoMod() error {
	mods, err := filepath.Glob(filepath.Join(r.work, "home", "stdlib", "*", "*", "go.mod"))
	if err != nil {
		return err
	}
	var b strings.Builder
	goLine := ""
	for _, mod := range mods {
		data, err := os.ReadFile(mod)
		if err != nil {
			return err
		}
		if m := goDirective.Find(data); m != nil {
			goLine = string(m)
		}
		dir := filepath.Dir(mod)
		path := "martianoff/gala/" + filepath.Base(dir)
		fmt.Fprintf(&b, "require %s v0.0.0\nreplace %s => %q\n", path, path, filepath.ToSlash(dir))
	}
	if goLine == "" {
		return errors.New("gala left no standard library in its home")
	}
	return os.WriteFile(filepath.Join(r.work, "gen", "go.mod"), []byte("module "+genModule+"\n\n"+goLine+"\n\n"+b.String()), 0o644)
}

var goDirective = regexp.MustCompile(`(?m)^go [0-9.]+`)

// goBuild compiles the transpiled programs, and returns the go command's
// report for each that does not compile.
func (r *Runner) goBuild(programs []Program) (map[string]string, error) {
	if err := r.writeGoMod(); err != nil {
		return nil, err
	}
	var targets []string
	for _, p := range programs {
		targets = append(targets, "./"+p.Name+"/...")
	}
	out, err := r.goCommand(targets...)
	if err == nil {
		return nil, nil
	}
	// The go command compiles every package it can, and heads the errors of
	// each other one with its path.
	rejected := map[string]string{}
	headers := packageHeader.FindAllStringSubmatchIndex(out, -1)
	for i, h := range headers {
		end := len(out)
		if i+1 < len(headers) {
			end = headers[i+1][0]
		}
		name := out[h[2]:h[3]]
		rejected[name] += r.clean(out[h[0]:end], filepath.Join(r.work, "src", name))
	}
	if len(rejected) > 0 {
		return rejected, nil
	}
	// It could not load a package (an import that does not exist, say), and
	// then it compiles none: ask about each program on its own.
	reports, err := each(programs, max(1, runtime.NumCPU()/2), func(p Program) (string, error) {
		out, err := r.goCommand("./" + p.Name + "/...")
		if err != nil && out == "" {
			return "", err
		}
		if err == nil {
			return "", nil
		}
		return r.clean(out, r.src(p)), nil
	})
	return nonEmpty(reports), err
}

var packageHeader = regexp.MustCompile(`(?m)^# ` + regexp.QuoteMeta(genModule) + `/([a-z0-9_]+)`)

// goCommand runs go build on the targets, writing the programs' binaries.
func (r *Runner) goCommand(targets ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	args := append([]string{"build", "-ldflags=-s -w", "-o", filepath.Join(r.work, "bin") + string(filepath.Separator)}, targets...)
	cmd := exec.CommandContext(ctx, r.gobin, args...)
	cmd.Dir, cmd.Env = filepath.Join(r.work, "gen"), r.env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = fmt.Errorf("go build did not finish within %s", buildTimeout)
	}
	return normalizeEOL(string(out)), err
}

// galaBuild builds the program with the gala build command, and returns its
// report if it is rejected.
func (r *Runner) galaBuild(p Program) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.cfg.Gala, "build", "-o", r.bin(p))
	cmd.Dir, cmd.Env = r.src(p), r.env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", fmt.Errorf("gala build did not finish within %s", buildTimeout)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return "", err
	}
	if err == nil {
		return "", nil
	}
	if len(out) == 0 {
		return err.Error(), nil
	}
	// gala build frames an error's position on a line of its own.
	return framedPosition.ReplaceAllString(r.clean(string(out), r.src(p)), " --> "), nil
}

var framedPosition = regexp.MustCompile(`\n *--> `)

// run runs a built program in its module's directory, unless it is one that
// only has to compile.
func (r *Runner) run(p Program) (Outcome, error) {
	if p.Builds {
		return Outcome{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	if _, err := os.Stat(r.bin(p)); err != nil {
		return Outcome{Rejected: "there is no main package to run"}, nil
	}
	cmd := exec.CommandContext(ctx, r.bin(p))
	cmd.Dir, cmd.Env = r.src(p), r.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	o := Outcome{Ran: true, Stdout: normalizeEOL(stdout.String()), Stderr: normalizeEOL(stderr.String()), TimedOut: ctx.Err() != nil}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		o.Exit = exit.ExitCode()
	} else if err != nil && !o.TimedOut {
		return o, err
	}
	return o, nil
}
