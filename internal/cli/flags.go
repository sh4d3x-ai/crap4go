// Package cli implements the crap4go command-line interface.
package cli

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type cliOptions struct {
	configPath   string
	threshold    float64
	coverprofile string
	runTests     bool
	format       string
	top          int
	changed      bool
	diff         bool
	diffBase     string
	thresholdSet bool
	coverSet     bool
	runSet       bool
	formatSet    bool
	topSet       bool
	configSet    bool
}

func parseAnalyzeFlags(command string, args []string, stderr io.Writer) (cliOptions, []string, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	opts := cliOptions{configPath: "crap4go.yaml", format: "console"}
	flags.StringVar(&opts.configPath, "config", opts.configPath, "")
	flags.Float64Var(&opts.threshold, "threshold", 30, "")
	flags.StringVar(&opts.coverprofile, "coverprofile", "coverage.out", "")
	flags.BoolVar(&opts.runTests, "run-tests", false, "")
	flags.StringVar(&opts.format, "format", "console", "")
	flags.IntVar(&opts.top, "top", 0, "")
	flags.BoolVar(&opts.changed, "changed", false, "")
	flags.BoolVar(&opts.diff, "diff", false, "")
	flags.StringVar(&opts.diffBase, "diff-base", "", "")
	if err := flags.Parse(args); err != nil {
		return opts, nil, err
	}
	for _, pattern := range flags.Args() {
		if strings.HasPrefix(strings.TrimSpace(pattern), "-") {
			return opts, nil, fmt.Errorf("pattern must not start with '-'")
		}
	}
	if strings.HasPrefix(strings.TrimSpace(opts.diffBase), "-") {
		return opts, nil, fmt.Errorf("--diff-base must not start with '-'")
	}
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "threshold":
			opts.thresholdSet = true
		case "coverprofile":
			opts.coverSet = true
		case "run-tests":
			opts.runSet = true
		case "format":
			opts.formatSet = true
		case "top":
			opts.topSet = true
		case "config":
			opts.configSet = true
		}
	})
	normalized := make([]string, len(flags.Args()))
	for i, pattern := range flags.Args() {
		normalized[i] = normalizePattern(pattern)
	}
	return opts, normalized, nil
}

func moduleRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod found from %s", cwd)
		}
		dir = parent
	}
}

func resolveUserPath(root, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return path
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	cwd, err := os.Getwd()
	if err == nil {
		cwdCandidate := filepath.Clean(filepath.Join(cwd, path))
		if _, statErr := os.Stat(cwdCandidate); statErr == nil {
			return cwdCandidate
		}
	}
	rootCandidate := filepath.Clean(filepath.Join(root, path))
	if _, statErr := os.Stat(rootCandidate); statErr == nil {
		return rootCandidate
	}
	if err == nil {
		return filepath.Clean(filepath.Join(cwd, path))
	}
	return filepath.Clean(filepath.Join(root, path))
}

func readModulePath(root string) (string, error) {
	data, err := fs.ReadFile(os.DirFS(root), "go.mod")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("go.mod has no module directive")
}
