// Command regress runs the regression corpus with a gala binary, or compares
// two. See regression/README.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"martianoff/gala/internal/regress"
	"martianoff/gala/internal/transpiler/analyzer"
)

func main() {
	gala := flag.String("gala", "", "the gala binary to check (required)")
	release := flag.String("release", "", "compare with this gala binary, instead of checking the expected results")
	corpus := flag.String("corpus", filepath.Join(os.Getenv("BUILD_WORKSPACE_DIRECTORY"), "regression", "testdata"), "the corpus directory")
	workers := flag.Int("workers", 0, "how many gala processes transpile (default: by the number of programs)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: regress --gala <binary> [--release <binary>] [program ...]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *gala == "" {
		flag.Usage()
		os.Exit(2)
	}
	problems, err := run(*gala, *release, *corpus, *workers, flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "regress:", err)
		os.Exit(2)
	}
	if problems > 0 {
		os.Exit(1)
	}
}

func run(gala, release, corpus string, workers int, names []string) (problems int, err error) {
	// bazel run starts the command elsewhere.
	if wd := os.Getenv("BUILD_WORKING_DIRECTORY"); wd != "" {
		if err := os.Chdir(wd); err != nil {
			return 0, err
		}
	}
	all, err := regress.Load(corpus)
	if err != nil {
		return 0, err
	}
	programs, err := regress.Select(all, names)
	if err != nil {
		return 0, err
	}
	outcomes := func(binary string) (map[string]regress.Outcome, error) {
		path, err := filepath.Abs(binary)
		if err != nil {
			return nil, err
		}
		work, err := os.MkdirTemp("", "gala-regress-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(work)
		r, err := regress.NewRunner(regress.Config{Gala: path, GoRoot: analyzer.GoSDKRoot(), Work: work, Workers: workers})
		if err != nil {
			return nil, err
		}
		return r.Run(programs)
	}

	start := time.Now()
	now, err := outcomes(gala)
	if err != nil {
		return 0, err
	}
	var old map[string]regress.Outcome
	if release != "" {
		if old, err = outcomes(release); err != nil {
			return 0, err
		}
	}
	for _, p := range programs {
		problem := ""
		if release != "" {
			problem = regress.Regression(old[p.Name], now[p.Name])
		} else {
			problem = p.Check(now[p.Name])
		}
		if problem != "" {
			problems++
			fmt.Printf("%s: %s\n\n", p.Name, problem)
		}
	}
	fmt.Println(regress.Summary(programs, len(all), problems, time.Since(start)))
	return problems, nil
}
