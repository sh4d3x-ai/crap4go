// Package cli implements the crap4go command-line interface.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sh4d3x-ai/crap4go/internal/complexity"
	"github.com/sh4d3x-ai/crap4go/internal/config"
	"github.com/sh4d3x-ai/crap4go/internal/coverage"
	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
	"github.com/sh4d3x-ai/crap4go/internal/report"
	"github.com/sh4d3x-ai/crap4go/internal/score"
)

// Run executes the CLI and returns a process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithVersion(args, "dev", stdout, stderr)
}

// RunWithVersion executes the CLI with the supplied build version.
func RunWithVersion(args []string, version string, stdout, stderr io.Writer) int {
	return runWithRunners(args, version, stdout, stderr, nil, nil)
}

// TestRunner executes go test for an analysis run.
type TestRunner interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// OSTestRunner executes go test on the host.
type OSTestRunner struct{}

// Run executes go test with argument arrays.
func (OSTestRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

// RunWithRunner executes the CLI with injected git and test runners.
func RunWithRunner(args []string, stdout, stderr io.Writer, gitRunner gitscope.Runner, testRunner TestRunner) int {
	return runWithRunners(args, "dev", stdout, stderr, gitRunner, testRunner)
}

func runWithRunners(args []string, version string, stdout, stderr io.Writer, gitRunner gitscope.Runner, testRunner TestRunner) int {
	if stdout == nil || stderr == nil {
		return 2
	}
	if containsVersion(args) {
		return runVersion(args, version, stdout, stderr)
	}
	command, rest := splitCommand(args)
	switch command {
	case "init":
		return runInit(rest, stdout, stderr)
	case "version":
		return runVersion(rest, version, stdout, stderr)
	case "help", "--help", "-h":
		return runHelp(stdout)
	case "analyze", "check":
		return runAnalyze(command, rest, stdout, stderr, gitRunner, testRunner)
	default:
		return runAnalyze("analyze", rest, stdout, stderr, gitRunner, testRunner)
	}
}

func containsVersion(args []string) bool {
	for _, arg := range args {
		if arg == "--version" {
			return true
		}
	}
	return false
}

func splitCommand(args []string) (string, []string) {
	if len(args) == 0 {
		return "analyze", nil
	}
	switch args[0] {
	case "analyze", "check", "init", "version", "help", "--help", "-h":
		return args[0], args[1:]
	default:
		if strings.HasPrefix(args[0], "-") {
			return "analyze", args
		}
		return "analyze", args
	}
}

func runVersion(_ []string, version string, stdout, _ io.Writer) int {
	if version == "" {
		version = "dev"
	}
	_, _ = fmt.Fprintf(stdout, "crap4go %s\n", version)
	return 0
}

func runHelp(stdout io.Writer) int {
	_, _ = io.WriteString(stdout, `crap4go - CRAP-metric Go quality gate

Usage:
  crap4go analyze [flags] [patterns...]
  crap4go check [flags]
  crap4go init [--force]
  crap4go version
  crap4go --version

Flags:
  --config <path>       Config file (default crap4go.yaml if present)
  --threshold <n>       Override crap.threshold
  --coverprofile <path> Override coverage.profile
  --run-tests           Run go test with a cover profile
  --changed             Scope to changed files
  --diff                Scope to lines changed since HEAD
  --diff-base <ref>     Scope to lines changed since ref
  --format <format>     console or json (default console)
  --top <n>             Console tail limit (0 = all violations + top 10)
  --help                Show this help
  --version             Print build version
`)
	return 0
}

func runInit(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	force := flags.Bool("force", false, "overwrite existing config")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	path := "crap4go.yaml"
	info, lstatErr := os.Lstat(path)
	if lstatErr == nil && info.Mode()&os.ModeSymlink != 0 {
		_, _ = fmt.Fprintln(stderr, "init config: refusing to write through symlink")
		return 2
	}
	_, err := os.Stat(path)
	if err == nil && !*force {
		_, _ = fmt.Fprintln(stderr, "config already exists; use --force to overwrite")
		return 2
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		_, _ = fmt.Fprintf(stderr, "init config: %v\n", err)
		return 2
	}
	if err := writeInitConfig(path); err != nil {
		_, _ = fmt.Fprintf(stderr, "init config: %v\n", err)
		return 2
	}
	_, _ = fmt.Fprintf(stdout, "created %s\n", path)
	return 0
}

func writeInitConfig(path string) error {
	defaultYAML := `version: 1
threshold: 30
sources: ["./..."]
exclude:
  - "**/*_test.go"
  - "internal/mocks/**"
crap:
  enabled: true
  threshold: 30
coverage:
  profile: coverage.out
  run_tests: false
  required: true
  missing: zero
`
	temp, err := os.CreateTemp(".", ".crap4go.yaml-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	cleanupTemp := true
	defer func() {
		_ = temp.Close()
		if cleanupTemp {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temp.WriteString(defaultYAML); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	current, lstatErr := os.Lstat(path)
	if lstatErr == nil && current.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink")
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	cleanupTemp = false
	return nil
}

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

func runAnalyze(command string, args []string, stdout, stderr io.Writer, gitRunner gitscope.Runner, testRunner TestRunner) int {
	opts, patterns, err := parseAnalyzeFlags(command, args, stderr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	root, err := moduleRoot()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analyze: %v\n", err)
		return 3
	}
	opts.configPath = resolveUserPath(root, opts.configPath)
	if opts.coverSet {
		opts.coverprofile = resolveUserPath(root, opts.coverprofile)
	}
	fsys := os.DirFS(root)
	cfg, code := loadCLIConfig(fsys, opts, stderr)
	if code != 0 {
		return code
	}
	generatedProfile, code := prepareProfile(root, cfg, opts, patterns, testRunner, stderr)
	if code != 0 {
		return code
	}
	if generatedProfile != "" {
		defer removeGeneratedProfile(generatedProfile, stderr)
	}
	return executeAnalysis(command, root, fsys, cfg, opts, patterns, generatedProfile, gitRunner, stdout, stderr)
}

func loadCLIConfig(fsys fs.FS, opts cliOptions, stderr io.Writer) (config.Config, int) {
	overrides := buildOverrides(opts)
	cfg, err := config.Load(fsys, opts.configPath, overrides)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config error: %v\n", err)
		return config.Config{}, 2
	}
	if code := validateCLIOptions(opts, fsys, stderr); code != 0 {
		return config.Config{}, code
	}
	return cfg, 0
}

func buildOverrides(opts cliOptions) config.FlagOverrides {
	overrides := config.FlagOverrides{}
	if opts.thresholdSet {
		overrides.Threshold = &opts.threshold
	}
	if opts.coverSet {
		overrides.Coverprofile = &opts.coverprofile
	}
	if opts.runSet {
		overrides.RunTests = &opts.runTests
	}
	return overrides
}

func validateCLIOptions(opts cliOptions, fsys fs.FS, stderr io.Writer) int {
	if code := validateFormat(opts, stderr); code != 0 {
		return code
	}
	if code := validateTop(opts, stderr); code != 0 {
		return code
	}
	return validateExplicitConfig(opts, fsys, stderr)
}

func validateFormat(opts cliOptions, stderr io.Writer) int {
	if opts.formatSet && opts.format != "console" && opts.format != "json" {
		_, _ = fmt.Fprintf(stderr, "invalid format %q: must be console or json\n", opts.format)
		return 2
	}
	return 0
}

func validateTop(opts cliOptions, stderr io.Writer) int {
	if opts.topSet && opts.top < 0 {
		_, _ = fmt.Fprintf(stderr, "top must be >= 0\n")
		return 2
	}
	return 0
}

func validateExplicitConfig(opts cliOptions, fsys fs.FS, stderr io.Writer) int {
	if opts.configSet {
		if _, err := os.ReadFile(opts.configPath); err != nil {
			if fsys != nil {
				if _, fsErr := fs.ReadFile(fsys, opts.configPath); fsErr == nil {
					return 0
				}
			}
			_, _ = fmt.Fprintf(stderr, "config error: %v\n", err)
			return 2
		}
	}
	return 0
}

func prepareProfile(root string, cfg config.Config, opts cliOptions, patterns []string, testRunner TestRunner, stderr io.Writer) (string, int) {
	var generatedProfile string
	if cfg.Coverage.RunTests && !opts.runSet {
		_, _ = fmt.Fprintln(stderr, "warning: coverage.run_tests in crap4go.yaml ignored; pass --run-tests to run go test")
	}
	if opts.runTests {
		var err error
		generatedProfile, err = runTests(root, patternsFor(cfg, patterns), testRunner)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "go test failed: %v\n", err)
			return "", 3
		}
	}
	return generatedProfile, 0
}

func removeGeneratedProfile(generatedProfile string, stderr io.Writer) {
	if removeErr := os.Remove(generatedProfile); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		_, _ = fmt.Fprintf(stderr, "cleanup generated profile: %v\n", removeErr)
	}
}

func executeAnalysis(command, root string, fsys fs.FS, cfg config.Config, opts cliOptions, patterns []string, generatedProfile string, gitRunner gitscope.Runner, stdout, stderr io.Writer) int {
	modulePath, err := readModulePath(root)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return 3
	}
	units, err := analyzeUnits(fsys, modulePath, cfg, patterns)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return 3
	}
	units, code := applyGitScope(root, opts, units, gitRunner, stderr)
	if code != 0 {
		return code
	}
	blocks, code := loadCoverageBlocks(root, cfg, generatedProfile, modulePath, stderr)
	if code != 0 {
		return code
	}
	return scoreAndWrite(command, units, blocks, cfg, opts, stdout, stderr)
}

func analyzeUnits(fsys fs.FS, modulePath string, cfg config.Config, patterns []string) ([]complexity.Unit, error) {
	return complexity.Analyze(fsys, modulePath, complexity.Options{
		Sources: cfg.Sources, Patterns: patterns, Exclude: cfg.Exclude,
	})
}

func applyGitScope(root string, opts cliOptions, units []complexity.Unit, runner gitscope.Runner, stderr io.Writer) ([]complexity.Unit, int) {
	if opts.changed || opts.diff || opts.diffBase != "" {
		files, lines, err := gitScope(root, opts, runner)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "git scope error: %v\n", err)
			return units, 2
		}
		scopeChanged := opts.changed
		scopeDiff := opts.diff || opts.diffBase != ""
		return scopeUnits(units, scopeChanged, files, scopeDiff, lines), 0
	}
	return units, 0
}

func loadCoverageBlocks(root string, cfg config.Config, generatedProfile, modulePath string, stderr io.Writer) ([]coverage.Block, int) {
	if generatedProfile != "" {
		return parseGeneratedCoverage(generatedProfile, modulePath, stderr)
	}
	return parseConfiguredCoverage(root, cfg, modulePath, stderr)
}

func parseGeneratedCoverage(generatedProfile, modulePath string, stderr io.Writer) ([]coverage.Block, int) {
	profile, err := os.ReadFile(generatedProfile)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return nil, 3
	}
	blocks, err := coverage.ParseProfile(strings.NewReader(string(profile)), modulePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return nil, 3
	}
	return blocks, 0
}

func parseConfiguredCoverage(root string, cfg config.Config, modulePath string, stderr io.Writer) ([]coverage.Block, int) {
	profilePath := resolveUserPath(root, cfg.Coverage.Profile)
	profile, err := os.ReadFile(profilePath)
	if err != nil {
		if cfg.Coverage.Required {
			_, _ = fmt.Fprintf(stderr, "coverage profile required: %v\n", err)
			return nil, 3
		}
		return nil, 0
	}
	blocks, err := coverage.ParseProfile(strings.NewReader(string(profile)), modulePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return nil, 3
	}
	return blocks, 0
}

func scoreAndWrite(command string, units []complexity.Unit, blocks []coverage.Block, cfg config.Config, opts cliOptions, stdout, stderr io.Writer) int {
	result, err := evaluateUnits(units, blocks, cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return 3
	}
	return writeAnalysisResult(command, cfg, result, opts, stdout, stderr)
}

func evaluateUnits(units []complexity.Unit, blocks []coverage.Block, cfg config.Config) (score.Result, error) {
	unitRanges, unitInputs := scoreInputs(units)
	stats := coverage.Attribute(unitRanges, blocks)
	missingPolicy := score.MissingZero
	if cfg.Coverage.Missing == config.MissingSkip {
		missingPolicy = score.MissingSkip
	}
	return score.Evaluate(unitInputs, mapCoverageStats(stats), cfg.Crap.Threshold, missingPolicy)
}

func writeAnalysisResult(command string, cfg config.Config, result score.Result, opts cliOptions, stdout, stderr io.Writer) int {
	format := report.FormatConsole
	if opts.formatSet && opts.format == "json" {
		format = report.FormatJSON
	}
	if err := report.Write(stdout, result, report.WriteOptions{Format: format, Top: opts.top}); err != nil {
		_, _ = fmt.Fprintf(stderr, "report error: %v\n", err)
		return 3
	}
	if command == "check" && !cfg.Crap.Enabled {
		return 0
	}
	if result.Summary.Violations > 0 {
		return 1
	}
	return 0
}

func scoreInputs(units []complexity.Unit) ([]coverage.UnitRange, []score.UnitInput) {
	unitRanges := make([]coverage.UnitRange, 0, len(units))
	unitInputs := make([]score.UnitInput, 0, len(units))
	for _, unit := range units {
		unitRanges = append(unitRanges, coverage.UnitRange{
			ID: unit.ID, File: unit.File, Line: unit.Line, EndLine: unit.EndLine,
		})
		unitInputs = append(unitInputs, score.UnitInput{
			ID: unit.ID, File: unit.File, Line: unit.Line, Complexity: unit.Complexity,
		})
	}
	return unitRanges, unitInputs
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
	return opts, flags.Args(), nil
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

func patternsFor(cfg config.Config, patterns []string) []string {
	if len(patterns) > 0 {
		return patterns
	}
	if len(cfg.Sources) > 0 {
		return cfg.Sources
	}
	return []string{"./..."}
}

func runTests(root string, patterns []string, runner TestRunner) (string, error) {
	temp, err := os.CreateTemp("", "crap4go-cover-*.out")
	if err != nil {
		return "", err
	}
	name := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	args := []string{"test", "-coverprofile=" + name}
	args = append(args, patterns...)
	if runner == nil {
		runner = OSTestRunner{}
	}
	output, err := runner.Run(context.Background(), root, args...)
	if err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return name, nil
}

func gitScope(root string, opts cliOptions, runner gitscope.Runner) (map[string]struct{}, map[string][]gitscope.LineRange, error) {
	if runner == nil {
		runner = gitscope.OSRunner{}
	}
	files, err := gitScopeFiles(root, opts, runner)
	if err != nil {
		return nil, nil, err
	}
	lines, err := gitScopeLines(root, opts, runner)
	if err != nil {
		return nil, nil, err
	}
	return files, lines, nil
}

func gitScopeFiles(root string, opts cliOptions, runner gitscope.Runner) (map[string]struct{}, error) {
	files := make(map[string]struct{})
	if opts.changed {
		changed, err := changedGitFiles(root, runner)
		if err != nil {
			return nil, err
		}
		files = changed
	}
	return files, nil
}

func gitScopeLines(root string, opts cliOptions, runner gitscope.Runner) (map[string][]gitscope.LineRange, error) {
	lines := make(map[string][]gitscope.LineRange)
	if opts.diff || opts.diffBase != "" {
		changedLines, err := changedGitLines(root, opts, runner)
		if err != nil {
			return nil, err
		}
		lines = changedLines
	}
	return lines, nil
}

func changedGitFiles(root string, runner gitscope.Runner) (map[string]struct{}, error) {
	return gitscope.ChangedFiles(context.Background(), runner, root)
}

func changedGitLines(root string, opts cliOptions, runner gitscope.Runner) (map[string][]gitscope.LineRange, error) {
	base := "HEAD"
	if opts.diffBase != "" {
		base = opts.diffBase
	}
	return gitscope.ChangedLines(context.Background(), runner, root, base)
}

func scopeUnits(
	units []complexity.Unit,
	scopeChanged bool,
	files map[string]struct{},
	scopeDiff bool,
	lines map[string][]gitscope.LineRange,
) []complexity.Unit {
	if scopeChanged && len(files) == 0 {
		return nil
	}
	if scopeDiff && len(lines) == 0 {
		return nil
	}
	scoped := make([]complexity.Unit, 0, len(units))
	for _, unit := range units {
		if scopeChanged && !unitMatchesFiles(unit, files) {
			continue
		}
		if scopeDiff && !unitMatchesLines(unit, lines) {
			continue
		}
		scoped = append(scoped, unit)
	}
	return scoped
}

func unitMatchesFiles(unit complexity.Unit, files map[string]struct{}) bool {
	_, ok := files[unit.File]
	return ok
}

func unitMatchesLines(unit complexity.Unit, lines map[string][]gitscope.LineRange) bool {
	ranges, ok := lines[unit.File]
	if !ok {
		return false
	}
	for _, lineRange := range ranges {
		if unitInRange(unit, lineRange) {
			return true
		}
	}
	return false
}

func unitInRange(unit complexity.Unit, lineRange gitscope.LineRange) bool {
	return unit.Line <= lineRange.End && unit.EndLine >= lineRange.Start
}

func mapCoverageStats(stats map[string]coverage.StatementStats) map[string]score.StatementStats {
	result := make(map[string]score.StatementStats, len(stats))
	for key, value := range stats {
		result[key] = score.StatementStats{Covered: value.Covered, Total: value.Total, Cov: value.Cov}
	}
	return result
}
