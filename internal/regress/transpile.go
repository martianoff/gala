package regress

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"martianoff/gala/cmd/gala/commands/worker"
	"martianoff/gala/internal/transpiler/genheader"
)

// transpileTimeout bounds one package; the first also loads the standard
// library. Anything that takes this long hangs.
const transpileTimeout = 3 * time.Minute

// galaWorker is a gala process transpiling package after package, as Bazel
// runs it (gala --persistent_worker). One `gala build` per program would
// start a process and load the standard library each time.
type galaWorker struct {
	r      *Runner
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.Reader
	stderr bytes.Buffer
}

func (r *Runner) startWorker() (*galaWorker, error) {
	w := &galaWorker{r: r, cmd: exec.Command(r.cfg.Gala, "--persistent_worker")}
	w.cmd.Env, w.cmd.Dir, w.cmd.Stderr = r.env, r.work, &w.stderr
	var err error
	if w.in, err = w.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if w.out, err = w.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	return w, w.cmd.Start()
}

// stop ends the worker, which holds nothing worth a clean exit.
func (w *galaWorker) stop() {
	w.in.Close()
	w.cmd.Process.Kill()
	w.cmd.Wait()
}

// request runs one command in the worker and returns its report, which is
// empty when it succeeded. The error is for a worker that died or hangs, and
// that is stopped.
func (w *galaWorker) request(args []string) (report string, err error) {
	timer := time.AfterFunc(transpileTimeout, func() { w.cmd.Process.Kill() })
	resp, err := func() (*worker.WorkResponse, error) {
		if err := worker.WriteRequest(w.in, &worker.WorkRequest{Arguments: args}); err != nil {
			return nil, err
		}
		return worker.ReadResponse(w.out)
	}()
	switch {
	case !timer.Stop():
		w.stop()
		return "", fmt.Errorf("gala did not finish within %s", transpileTimeout)
	case err != nil:
		w.stop() // stderr is complete only now
		return "", fmt.Errorf("gala died: %w\n%s", err, w.stderr.String())
	case resp.ExitCode == 0:
		return "", nil
	case resp.Output == "":
		return fmt.Sprintf("gala failed with status %d and no message", resp.ExitCode), nil
	}
	return resp.Output, nil
}

// transpile turns the staged program's packages (see galaPackages) into Go,
// beside its hand-written files, and returns the compiler's report if it is
// rejected.
func (w *galaWorker) transpile(p Program, packages [][]string) (report string, err error) {
	src, gen := w.r.src(p), w.r.gen(p)
	var reports []string
	for _, files := range packages {
		var in, out []string
		for _, f := range files {
			in = append(in, filepath.Join(src, f))
			out = append(out, filepath.Join(gen, genheader.OutputName(f)))
		}
		report, err := w.request([]string{"transpile-package",
			"--inputs", strings.Join(in, ","),
			"--outputs", strings.Join(out, ","),
			"--search", src,
			"--goroot", w.r.cfg.GoRoot,
		})
		if err != nil {
			return "", err
		}
		if report != "" {
			reports = append(reports, w.r.clean(report, src))
		}
	}
	return strings.Join(reports, "\n"), nil
}

// galaPackages is the .gala files below root that a build compiles, by package
// directory, in a fixed order.
func galaPackages(root string) ([][]string, error) {
	byDir := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".gala") || strings.HasSuffix(path, "_test.gala") {
			return err
		}
		rel, err := filepath.Rel(root, path)
		byDir[filepath.Dir(rel)] = append(byDir[filepath.Dir(rel)], rel)
		return err
	})
	dirs := slices.Sorted(maps.Keys(byDir))
	slices.Reverse(dirs) // libraries before the root package, as reports read best
	packages := make([][]string, len(dirs))
	for i, dir := range dirs {
		packages[i] = byDir[dir]
	}
	return packages, err
}
