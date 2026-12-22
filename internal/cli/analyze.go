// Package cli implements the crap4go command-line interface.
package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sh4d3x-ai/crap4go/internal/complexity"
	"github.com/sh4d3x-ai/crap4go/internal/config"
	"github.com/sh4d3x-ai/crap4go/internal/coverage"
	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
	"github.com/sh4d3x-ai/crap4go/internal/report"
	"github.com/sh4d3x-ai/crap4go/internal/score"
)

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
	for _, warning := range cfg.Deprecations {
		_, _ = fmt.Fprintln(stderr, warning)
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
	if !opts.configSet {
		return 0
	}
	_, readErr := os.ReadFile(opts.configPath)
	if readErr == nil || explicitConfigInFS(fsys, opts.configPath) {
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "config error: %v\n", readErr)
	return 2
}

func explicitConfigInFS(fsys fs.FS, path string) bool {
	if fsys == nil {
		return false
	}
	_, err := fs.ReadFile(fsys, path)
	return err == nil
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
		return reportAnalysisError(err, cfg, patterns, stderr)
	}
	units, code := applyGitScope(root, opts, units, gitRunner, stderr)
	if code != 0 {
		return code
	}
	blocks, code := loadCoverageBlocks(root, cfg, generatedProfile, modulePath, units, stderr)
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

func reportAnalysisError(err error, cfg config.Config, patterns []string, stderr io.Writer) int {
	if errors.Is(err, complexity.ErrInvalidPattern) {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return 2
	}
	if errors.Is(err, complexity.ErrNoMatchingFiles) {
		selection := patterns
		if len(selection) == 0 {
			selection = cfg.Sources
		}
		if len(selection) == 0 {
			selection = []string{"./..."}
		}
		_, _ = fmt.Fprintf(stderr, "analysis error: no analyzable Go files matched source patterns; selection %q; nested go.mod directories below the module root are skipped\n", selection)
		return 2
	}
	_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
	return 3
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

func loadCoverageBlocks(root string, cfg config.Config, generatedProfile, modulePath string, units []complexity.Unit, stderr io.Writer) ([]coverage.Block, int) {
	if generatedProfile != "" {
		return parseGeneratedCoverage(generatedProfile, modulePath, stderr)
	}
	return parseConfiguredCoverage(root, cfg, modulePath, units, stderr)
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

func parseConfiguredCoverage(root string, cfg config.Config, modulePath string, units []complexity.Unit, stderr io.Writer) ([]coverage.Block, int) {
	profilePath := resolveUserPath(root, cfg.Coverage.Profile)
	profile, err := os.ReadFile(profilePath)
	if err != nil {
		if cfg.Coverage.Required {
			_, _ = fmt.Fprintf(stderr, "coverage profile required: %v\n", err)
			return nil, 3
		}
		return nil, 0
	}
	warnStaleProfile(root, profilePath, units, stderr)
	blocks, err := coverage.ParseProfile(strings.NewReader(string(profile)), modulePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analysis error: %v\n", err)
		return nil, 3
	}
	return blocks, 0
}

func profileWarningPath(root, profilePath string, rel func(string, string) (string, error)) string {
	relPath, err := rel(root, profilePath)
	if err != nil {
		return filepath.Base(profilePath)
	}
	if relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
		return filepath.Base(profilePath)
	}
	if relPath == "." {
		return filepath.Base(profilePath)
	}
	return filepath.ToSlash(relPath)
}

func warnStaleProfile(root, profilePath string, units []complexity.Unit, stderr io.Writer) {
	profileInfo, err := os.Stat(profilePath)
	if err != nil {
		return
	}
	profileDisplay := profileWarningPath(root, profilePath, filepath.Rel)
	staleFiles := make(map[string]struct{})
	for _, unit := range units {
		file := filepath.ToSlash(unit.File)
		staleFiles[file] = struct{}{}
	}
	files := make([]string, 0, len(staleFiles))
	for file := range staleFiles {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		sourcePath := filepath.Join(root, filepath.FromSlash(file))
		sourceInfo, statErr := os.Stat(sourcePath)
		if statErr == nil && sourceInfo.ModTime().After(profileInfo.ModTime()) {
			_, _ = fmt.Fprintf(stderr, "warning: coverage profile %s is older than analyzed source (%s); re-run tests to refresh\n", profileDisplay, file)
			return
		}
	}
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
			ID: unit.ID, File: unit.File, Line: unit.Line, StartLine: unit.Line,
			StartCol: unit.Col, EndLine: unit.EndLine, EndCol: unit.EndCol,
		})
		unitInputs = append(unitInputs, score.UnitInput{
			ID: unit.ID, File: unit.File, Line: unit.Line, Col: unit.Col, Complexity: unit.Complexity,
		})
	}
	return unitRanges, unitInputs
}
