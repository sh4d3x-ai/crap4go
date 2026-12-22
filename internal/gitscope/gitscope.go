// Package gitscope determines changed files and lines using git.
package gitscope

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Runner executes a git process.
type Runner interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// OSRunner executes git with argument arrays.
type OSRunner struct{}

// Run executes git in dir.
func (OSRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.As(err, &exitErr) {
			detail := strings.TrimSpace(stderr.String())
			if detail != "" {
				return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), exitErr, detail)
			}
			return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), exitErr)
		}
		return nil, err
	}
	return out, nil
}

// LineRange is an inclusive range of changed source lines.
type LineRange struct {
	Start    int
	End      int
	Deletion bool
}

var hunkPattern = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

// ChangedFiles returns changed and untracked Go files, keyed by new path.
func ChangedFiles(ctx context.Context, r Runner, dir string) (map[string]struct{}, error) {
	if r == nil {
		return nil, fmt.Errorf("git scope: nil runner")
	}
	if _, err := r.Run(ctx, dir, "rev-parse", "--show-toplevel"); err != nil {
		return nil, fmt.Errorf("git scope: not a git repository: %w", err)
	}
	prefixOut, err := r.Run(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, fmt.Errorf("git scope: read module git prefix: %w", err)
	}
	prefix := strings.TrimSpace(string(prefixOut))
	out, err := r.Run(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, fmt.Errorf("git scope changed files: %w", err)
	}
	files := make(map[string]struct{})
	fields := strings.Split(string(out), "\x00")
	parseStatusFields(files, fields)
	return stripPrefix(files, prefix), nil
}

func parseStatusFields(files map[string]struct{}, fields []string) {
	for i := 0; i < len(fields); i++ {
		record := fields[i]
		if len(record) < 4 {
			continue
		}
		status := record[:2]
		pathText := record[3:]
		if status[0] == 'R' || status[1] == 'R' {
			if i+1 < len(fields) {
				i++
			}
			if pathText != "" {
				addGoFile(files, pathText)
			}
			continue
		}
		parseStatusRecord(files, status, record, pathText)
	}
}

func parseStatusRecord(files map[string]struct{}, status, record, pathText string) {
	if strings.HasPrefix(status, "??") {
		pathText = strings.TrimPrefix(record, "?? ")
		addGoFile(files, pathText)
		return
	}
	addGoFile(files, pathText)
}

func addGoFile(files map[string]struct{}, file string) {
	file = strings.TrimPrefix(file, "./")
	if strings.HasSuffix(file, ".go") {
		files[file] = struct{}{}
	}
}

func stripPrefix(files map[string]struct{}, prefix string) map[string]struct{} {
	if prefix == "" {
		return files
	}
	prefix = strings.Trim(prefix, "/")
	stripped := make(map[string]struct{}, len(files))
	for file := range files {
		file = strings.TrimPrefix(file, "./")
		if !strings.HasPrefix(file, prefix+"/") {
			continue
		}
		file = strings.TrimPrefix(file, prefix+"/")
		stripped[file] = struct{}{}
	}
	return stripped
}

func unquoteGitPath(path string) string {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "\"") {
		if unquoted, err := strconv.Unquote(path); err == nil {
			return unquoted
		}
	}
	if quote := strings.Index(path, "\""); quote >= 0 {
		if unquoted, err := strconv.Unquote(path[quote:]); err == nil {
			return path[:quote] + unquoted
		}
	}
	return strings.ReplaceAll(path, "\\\"", "\"")
}

func stripModulePrefix(path, prefix string) string {
	path = strings.TrimPrefix(path, "./")
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return path
	}
	if !strings.HasPrefix(path, prefix+"/") {
		return ""
	}
	return strings.TrimPrefix(path, prefix+"/")
}

func parseHunkLine(ranges map[string][]LineRange, currentFile, line string) (int, int, bool) {
	if currentFile == "" {
		return 0, 0, false
	}
	match := hunkPattern.FindStringSubmatch(line)
	if match == nil {
		return 0, 0, false
	}
	oldCount := 1
	if match[2] != "" {
		oldCount, _ = strconv.Atoi(match[2])
	}
	newStart, err := strconv.Atoi(match[3])
	if err != nil {
		return 0, 0, false
	}
	newCount := 1
	if match[4] != "" {
		newCount, err = strconv.Atoi(match[4])
		if err != nil {
			return 0, 0, false
		}
	}
	if newCount > 0 {
		ranges[currentFile] = append(ranges[currentFile], LineRange{Start: newStart, End: newStart + newCount - 1})
	}
	if newCount == 0 {
		ranges[currentFile] = append(ranges[currentFile], LineRange{Start: newStart, End: newStart, Deletion: true})
	}
	return oldCount, newCount, true
}

type diffParser struct {
	ranges       map[string][]LineRange
	prefix       string
	currentFile  string
	inHunk       bool
	remainingOld int
	remainingNew int
}

func (p *diffParser) resetHunk() {
	p.inHunk = false
	p.remainingOld = 0
	p.remainingNew = 0
}

func (p *diffParser) parseHeader(line string) bool {
	if !strings.HasPrefix(line, "+++ ") {
		return false
	}
	currentFile := strings.TrimPrefix(line, "+++ ")
	if currentFile == "/dev/null" {
		p.currentFile = ""
		return true
	}
	currentFile = strings.TrimPrefix(currentFile, "b/")
	currentFile = unquoteGitPath(currentFile)
	p.currentFile = stripModulePrefix(currentFile, p.prefix)
	return true
}

func (p *diffParser) consumeHunkLine(line string) {
	switch {
	case strings.HasPrefix(line, "-"):
		if p.remainingOld > 0 {
			p.remainingOld--
		}
	case strings.HasPrefix(line, "+"):
		if p.remainingNew > 0 {
			p.remainingNew--
		}
	case strings.HasPrefix(line, " "):
		if p.remainingOld > 0 {
			p.remainingOld--
		}
		if p.remainingNew > 0 {
			p.remainingNew--
		}
	}
	if p.remainingOld == 0 && p.remainingNew == 0 {
		p.resetHunk()
	}
}

func (p *diffParser) processLine(line string) {
	if strings.HasPrefix(line, "diff --git ") {
		p.resetHunk()
		p.currentFile = ""
		return
	}
	if p.inHunk && strings.HasPrefix(line, "+++ ") {
		p.consumeHunkLine(line)
		return
	}
	if p.parseHeaderIfOutside(line) {
		return
	}
	p.parseHunkOrConsume(line)
}

func (p *diffParser) parseHeaderIfOutside(line string) bool {
	if p.inHunk {
		return false
	}
	return p.parseHeader(line)
}

func (p *diffParser) parseHunkOrConsume(line string) {
	if oldCount, newCount, ok := parseHunkLine(p.ranges, p.currentFile, line); ok {
		p.inHunk = true
		p.remainingOld = oldCount
		p.remainingNew = newCount
		return
	}
	if p.inHunk {
		p.consumeHunkLine(line)
	}
}

func parseDiffOutput(out, prefix string) map[string][]LineRange {
	ranges := make(map[string][]LineRange)
	parser := diffParser{ranges: ranges, prefix: prefix}
	for _, line := range strings.Split(out, "\n") {
		parser.processLine(line)
	}
	return ranges
}

func gitPrefix(ctx context.Context, r Runner, dir string) (string, error) {
	prefixOut, err := r.Run(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return "", fmt.Errorf("git scope: read module git prefix: %w", err)
	}
	return strings.TrimSpace(string(prefixOut)), nil
}

func gitDiff(ctx context.Context, r Runner, dir, baseRef string) ([]byte, error) {
	ref := baseRef
	if ref == "" {
		ref = "HEAD"
	}
	resolvedOut, err := r.Run(ctx, dir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("git scope resolve diff base %q: %w", ref, err)
	}
	resolved := strings.TrimSpace(string(resolvedOut))
	if resolved == "" {
		return nil, fmt.Errorf("git scope resolve diff base %q: empty commit SHA", ref)
	}
	comparison := resolved
	if ref != "HEAD" {
		mergeOut, err := r.Run(ctx, dir, "merge-base", resolved, "HEAD")
		if err != nil {
			return nil, fmt.Errorf("git scope find merge base for %q: %w", ref, err)
		}
		comparison = strings.TrimSpace(string(mergeOut))
		if comparison == "" {
			return nil, fmt.Errorf("git scope find merge base for %q: empty commit SHA", ref)
		}
	}
	args := []string{
		"-c", "core.quotePath=false",
		"diff", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/",
		"--unified=0", "--end-of-options", comparison, "--",
	}
	out, err := r.Run(ctx, dir, args...)
	if err != nil {
		return nil, fmt.Errorf("git scope changed lines: %w", err)
	}
	return out, nil
}

func validateGitRepo(ctx context.Context, r Runner, dir string) error {
	if _, err := r.Run(ctx, dir, "rev-parse", "--show-toplevel"); err != nil {
		return fmt.Errorf("git scope: not a git repository: %w", err)
	}
	return nil
}

// ChangedLines returns inclusive changed line ranges keyed by new file path.
func ChangedLines(ctx context.Context, r Runner, dir, baseRef string) (map[string][]LineRange, error) {
	if r == nil {
		return nil, fmt.Errorf("git scope: nil runner")
	}
	if strings.HasPrefix(strings.TrimSpace(baseRef), "-") {
		return nil, fmt.Errorf("git scope: diff base must not start with '-'")
	}
	if err := validateGitRepo(ctx, r, dir); err != nil {
		return nil, err
	}
	prefix, err := gitPrefix(ctx, r, dir)
	if err != nil {
		return nil, err
	}
	out, err := gitDiff(ctx, r, dir, baseRef)
	if err != nil {
		return nil, err
	}
	ranges := parseDiffOutput(string(out), prefix)
	statusOut, err := r.Run(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, fmt.Errorf("git scope changed lines: %w", err)
	}
	for _, record := range strings.Split(string(statusOut), "\x00") {
		if strings.HasPrefix(record, "?? ") {
			pathText := strings.TrimPrefix(record, "?? ")
			pathText = stripModulePrefix(pathText, prefix)
			pathText = strings.TrimPrefix(pathText, "./")
			if strings.HasSuffix(pathText, ".go") {
				ranges[pathText] = []LineRange{{Start: 1, End: math.MaxInt}}
			}
		}
	}
	return ranges, nil
}
