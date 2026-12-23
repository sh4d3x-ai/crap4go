// Package report writes console and JSON CRAP reports.
package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/sh4d3x-ai/crap4go/internal/score"
)

// ErrNegativeTop indicates that the report Top option is negative.
var ErrNegativeTop = errors.New("top must be >= 0")

// Format selects a report output format.
type Format string

const (
	// FormatConsole writes a human-readable table.
	FormatConsole Format = "console"
	// FormatJSON writes the JSON Schema v1 document.
	FormatJSON Format = "json"
	// FormatGitHub writes GitHub Actions workflow error annotations.
	FormatGitHub Format = "github"
	// Console is a short alias for FormatConsole.
	Console = FormatConsole
	// JSON is a short alias for FormatJSON.
	JSON = FormatJSON
)

// WriteOptions controls report rendering.
type WriteOptions struct {
	Format  Format
	Top     int
	TTY     bool
	IsTTY   bool
	NoColor bool
}

// Write writes res to w in the selected format.
func Write(w io.Writer, res score.Result, opts WriteOptions) error {
	if w == nil {
		return fmt.Errorf("write report: nil writer")
	}
	if opts.Top < 0 {
		return fmt.Errorf("write report: invalid top %d: %w", opts.Top, ErrNegativeTop)
	}
	switch opts.Format {
	case FormatJSON:
		return writeJSON(w, res)
	case FormatGitHub:
		return writeGitHub(w, res)
	case FormatConsole, "":
		return writeConsole(w, res, opts)
	default:
		return fmt.Errorf("write report: unsupported format %q", opts.Format)
	}
}

func writeGitHub(w io.Writer, res score.Result) error {
	entries := append([]score.Entry(nil), res.Entries...)
	sortEntries(entries)
	for _, entry := range entries {
		if !entry.Violation || entry.Baselined {
			continue
		}
		file := escapeGitHubProperty(entry.File)
		crap := strconv.FormatFloat(round2(entry.CRAP), 'f', -1, 64)
		effectiveThreshold := res.Threshold
		if entry.Threshold != 0 || entry.Severity != "" {
			effectiveThreshold = entry.Threshold
		}
		threshold := strconv.FormatFloat(effectiveThreshold, 'f', -1, 64)
		coverage := strconv.FormatFloat(round2(entry.Coverage*100), 'f', -1, 64)
		message := fmt.Sprintf("%s CRAP %s exceeds threshold %s (complexity=%d, coverage=%s%%)",
			entry.ID, crap, threshold, entry.Complexity, coverage)
		command, title := "::error", "CRAP violation"
		if entry.Severity == score.SeverityWarning {
			command, title = "::warning", "CRAP warning"
		}
		if _, err := fmt.Fprintf(w, "%s file=%s,line=%d,title=%s::%s\n",
			command, file, entry.Line, title, escapeGitHubMessage(message)); err != nil {
			return fmt.Errorf("write GitHub annotation: %w", err)
		}
	}
	return nil
}

func escapeGitHubProperty(value string) string {
	replacer := strings.NewReplacer(
		"%", "%25",
		"\r", "%0D",
		"\n", "%0A",
		":", "%3A",
		",", "%2C",
	)
	return replacer.Replace(value)
}

func escapeGitHubMessage(value string) string {
	replacer := strings.NewReplacer(
		"%", "%25",
		"\r", "%0D",
		"\n", "%0A",
	)
	return replacer.Replace(value)
}

func writeJSON(w io.Writer, res score.Result) error {
	entries := append([]score.Entry(nil), res.Entries...)
	sortEntries(entries)
	documentEntries := make([]jsonEntry, 0, len(entries))
	for _, entry := range entries {
		item := jsonEntry{
			ID:         entry.ID,
			File:       entry.File,
			Line:       entry.Line,
			Complexity: entry.Complexity,
			Coverage:   round2(entry.Coverage),
			CRAP:       round2(entry.CRAP),
			Violation:  entry.Violation,
			Baselined:  entry.Baselined,
		}
		if entry.Severity != "" && (entry.Threshold != res.Threshold || entry.Severity == score.SeverityWarning) {
			threshold := entry.Threshold
			item.Threshold = &threshold
		}
		if entry.Severity == score.SeverityWarning {
			item.Severity = "warning"
		}
		documentEntries = append(documentEntries, item)
	}

	maxCRAP := maxEntryCRAP(entries)
	document := jsonReport{
		Schema:    1,
		Threshold: res.Threshold,
		Summary: jsonSummary{
			Functions:  len(entries),
			Violations: countViolations(entries),
			Warnings:   countWarnings(entries),
			MaxCRAP:    round2(maxCRAP),
		},
		Entries: documentEntries,
	}
	if res.Summary.BaselinedViolations > 0 {
		document.Summary.BaselinedViolations = &res.Summary.BaselinedViolations
	}
	if res.Summary.TotalCoverage != nil {
		total := round2(*res.Summary.TotalCoverage)
		document.Summary.TotalCoverage = &total
	}
	if res.Summary.MinTotalCoverage != nil {
		minimum := round2(*res.Summary.MinTotalCoverage)
		document.Summary.MinTotalCoverage = &minimum
	}
	if res.Summary.ChangedCoverage != nil {
		changed := round2(*res.Summary.ChangedCoverage)
		document.Summary.ChangedCoverage = &changed
	}
	if res.Summary.MinChangedCoverage != nil {
		minimum := round2(*res.Summary.MinChangedCoverage)
		document.Summary.MinChangedCoverage = &minimum
	}
	if len(res.UncoveredUnknown) > 0 {
		unknown := append([]score.UnknownEntry(nil), res.UncoveredUnknown...)
		sortUnknown(unknown)
		document.UncoveredUnknown = make([]jsonUnknownEntry, 0, len(unknown))
		for _, item := range unknown {
			document.UncoveredUnknown = append(document.UncoveredUnknown, jsonUnknownEntry{
				ID:   item.ID,
				File: item.File,
				Line: item.Line,
			})
		}
	}
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		return fmt.Errorf("write JSON report: %w", err)
	}
	return nil
}

func writeConsole(w io.Writer, res score.Result, opts WriteOptions) error {
	entries := append([]score.Entry(nil), res.Entries...)
	sortEntries(entries)
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Violation && !entries[j].Violation
	})

	_, _ = fmt.Fprintln(w, "CRAP · comp · cov% · function · file:line")
	printed := consoleEntries(entries, opts.Top)

	useColor := !opts.NoColor && !noColorEnv() && (opts.TTY || opts.IsTTY || isTTYWriter(w))
	for _, entry := range printed {
		if err := writeConsoleEntry(w, entry, useColor); err != nil {
			return fmt.Errorf("write console report: %w", err)
		}
	}
	return writeConsoleTail(w, res, entries)
}

func writeConsoleTail(w io.Writer, res score.Result, entries []score.Entry) error {
	maxCRAP := maxEntryCRAP(entries)
	warnings := countWarnings(entries)
	summary := fmt.Sprintf("%d functions, %d violations", len(entries), countViolations(entries))
	if warnings > 0 {
		summary += fmt.Sprintf(", %d warnings", warnings)
	}
	summary += fmt.Sprintf(", max CRAP %.2f (threshold %s)",
		maxCRAP, strconv.FormatFloat(res.Threshold, 'f', -1, 64))
	if _, err := fmt.Fprintln(w, summary); err != nil {
		return fmt.Errorf("write console summary: %w", err)
	}
	if res.Summary.MinTotalCoverage != nil && res.Summary.TotalCoverage != nil {
		if _, err := fmt.Fprintf(w, "total coverage: %.2f%% (minimum %.2f%%)\n",
			*res.Summary.TotalCoverage, *res.Summary.MinTotalCoverage); err != nil {
			return fmt.Errorf("write console total coverage: %w", err)
		}
	}
	if err := writeChangedCoverage(w, res); err != nil {
		return err
	}
	unknown := append([]score.UnknownEntry(nil), res.UncoveredUnknown...)
	sortUnknown(unknown)
	for _, item := range unknown {
		if _, err := fmt.Fprintf(w, "uncovered-unknown: %s · %s:%d\n", item.ID, item.File, item.Line); err != nil {
			return fmt.Errorf("write console uncovered unknown: %w", err)
		}
	}
	return nil
}

func writeChangedCoverage(w io.Writer, res score.Result) error {
	if res.Summary.ChangedCoverage != nil {
		if res.Summary.MinChangedCoverage != nil {
			if _, err := fmt.Fprintf(w, "changed-line coverage: %.2f%% (minimum %.2f%%)\n",
				*res.Summary.ChangedCoverage, *res.Summary.MinChangedCoverage); err != nil {
				return fmt.Errorf("write console changed-line coverage: %w", err)
			}
		} else if _, err := fmt.Fprintf(w, "changed-line coverage: %.2f%%\n", *res.Summary.ChangedCoverage); err != nil {
			return fmt.Errorf("write console changed-line coverage: %w", err)
		}
	}
	return nil
}

func consoleEntries(entries []score.Entry, top int) []score.Entry {
	printed := make([]score.Entry, 0, len(entries))
	nonViolations := make([]score.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.Violation && !entry.Baselined {
			printed = append(printed, entry)
		} else {
			nonViolations = append(nonViolations, entry)
		}
	}
	if top == 0 {
		top = 10
	}
	if top < len(nonViolations) {
		nonViolations = nonViolations[:top]
	}
	return append(printed, nonViolations...)
}

func writeConsoleEntry(w io.Writer, entry score.Entry, useColor bool) error {
	line := fmt.Sprintf("%.2f · %d · %.2f%% · %s · %s:%d",
		entry.CRAP, entry.Complexity, entry.Coverage*100, entry.ID, entry.File, entry.Line)
	switch {
	case entry.Baselined:
		line = "[baselined] " + line
	case entry.Violation && entry.Severity == score.SeverityWarning:
		if useColor {
			line = "\x1b[33m[warn]\x1b[0m " + line
		} else {
			line = "[warn] " + line
		}
	case useColor && entry.Violation:
		line = "\x1b[31m" + line + "\x1b[0m"
	default:
	}
	if _, err := fmt.Fprintln(w, line); err != nil {
		return err
	}
	return nil
}

type jsonReport struct {
	Schema           int                `json:"schema"`
	Threshold        float64            `json:"threshold"`
	Summary          jsonSummary        `json:"summary"`
	Entries          []jsonEntry        `json:"entries"`
	UncoveredUnknown []jsonUnknownEntry `json:"uncovered_unknown,omitempty"`
}

type jsonSummary struct {
	Functions           int      `json:"functions"`
	Violations          int      `json:"violations"`
	Warnings            int      `json:"warnings,omitempty"`
	BaselinedViolations *int     `json:"baselined_violations,omitempty"`
	MaxCRAP             float64  `json:"max_crap"`
	TotalCoverage       *float64 `json:"total_coverage,omitempty"`
	MinTotalCoverage    *float64 `json:"min_total_coverage,omitempty"`
	ChangedCoverage     *float64 `json:"changed_coverage,omitempty"`
	MinChangedCoverage  *float64 `json:"min_changed_coverage,omitempty"`
}

type jsonEntry struct {
	ID         string   `json:"id"`
	File       string   `json:"file"`
	Line       int      `json:"line"`
	Complexity int      `json:"complexity"`
	Coverage   float64  `json:"coverage"`
	CRAP       float64  `json:"crap"`
	Violation  bool     `json:"violation"`
	Baselined  bool     `json:"baselined,omitempty"`
	Threshold  *float64 `json:"threshold,omitempty"`
	Severity   string   `json:"severity,omitempty"`
}

type jsonUnknownEntry struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Line int    `json:"line"`
}

func sortUnknown(entries []score.UnknownEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].File != entries[j].File {
			return entries[i].File < entries[j].File
		}
		if entries[i].Line != entries[j].Line {
			return entries[i].Line < entries[j].Line
		}
		return entries[i].ID < entries[j].ID
	})
}

func sortEntries(entries []score.Entry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].CRAP != entries[j].CRAP {
			return entries[i].CRAP > entries[j].CRAP
		}
		if entries[i].File != entries[j].File {
			return entries[i].File < entries[j].File
		}
		if entries[i].Line != entries[j].Line {
			return entries[i].Line < entries[j].Line
		}
		return entries[i].ID < entries[j].ID
	})
}

func countViolations(entries []score.Entry) int {
	count := 0
	for _, entry := range entries {
		if entry.Violation && !entry.Baselined && entry.Severity != score.SeverityWarning {
			count++
		}
	}
	return count
}

func countWarnings(entries []score.Entry) int {
	count := 0
	for _, entry := range entries {
		if entry.Violation && !entry.Baselined && entry.Severity == score.SeverityWarning {
			count++
		}
	}
	return count
}

func maxEntryCRAP(entries []score.Entry) float64 {
	maxCRAP := 0.0
	for _, entry := range entries {
		if entry.CRAP > maxCRAP {
			maxCRAP = entry.CRAP
		}
	}
	return maxCRAP
}

func round2(value float64) float64 {
	rounded := math.Round(value*100) / 100
	if rounded == 0 {
		return 0
	}
	return rounded
}

func noColorEnv() bool {
	_, set := os.LookupEnv("NO_COLOR")
	return set
}

func isTTYWriter(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
