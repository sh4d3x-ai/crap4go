// Package cli implements the crap4go command-line interface.
package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/sh4d3x-ai/crap4go/internal/complexity"
	"github.com/sh4d3x-ai/crap4go/internal/config"
	"github.com/sh4d3x-ai/crap4go/internal/coverage"
	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
	"github.com/sh4d3x-ai/crap4go/internal/score"
)

func patternsFor(cfg config.Config, patterns []string) []string {
	if len(patterns) > 0 {
		return normalizePatterns(patterns)
	}
	if len(cfg.Sources) > 0 {
		return normalizePatterns(cfg.Sources)
	}
	return []string{"./..."}
}

func normalizePattern(pattern string) string {
	pattern = strings.TrimSpace(strings.ReplaceAll(pattern, `\`, "/"))
	pattern = strings.TrimRight(pattern, "/")
	if pattern == "" || pattern == "." {
		return "./..."
	}
	return pattern
}

func normalizePatterns(patterns []string) []string {
	normalized := make([]string, len(patterns))
	for i, pattern := range patterns {
		normalized[i] = normalizePattern(pattern)
	}
	return normalized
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
	if lineRange.Deletion {
		return unit.Line <= lineRange.Start && lineRange.Start < unit.EndLine
	}
	return unit.Line <= lineRange.End && unit.EndLine >= lineRange.Start
}

func mapCoverageStats(stats map[string]coverage.StatementStats) map[string]score.StatementStats {
	result := make(map[string]score.StatementStats, len(stats))
	for key, value := range stats {
		result[key] = score.StatementStats{Covered: value.Covered, Total: value.Total, Cov: value.Cov}
	}
	return result
}

func convertCoverageRanges(ranges map[string][]gitscope.LineRange) map[string][]coverage.LineRange {
	result := make(map[string][]coverage.LineRange, len(ranges))
	for file, lineRanges := range ranges {
		converted := make([]coverage.LineRange, 0, len(lineRanges))
		for _, lineRange := range lineRanges {
			if lineRange.Deletion {
				continue
			}
			converted = append(converted, coverage.LineRange{Start: lineRange.Start, End: lineRange.End})
		}
		result[file] = converted
	}
	return result
}
