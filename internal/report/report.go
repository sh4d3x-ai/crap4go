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
	case FormatConsole, "":
		return writeConsole(w, res, opts)
	default:
		return fmt.Errorf("write report: unsupported format %q", opts.Format)
	}
}

func writeJSON(w io.Writer, res score.Result) error {
	entries := append([]score.Entry(nil), res.Entries...)
	sortEntries(entries)
	documentEntries := make([]jsonEntry, 0, len(entries))
	for _, entry := range entries {
		documentEntries = append(documentEntries, jsonEntry{
			ID:         entry.ID,
			File:       entry.File,
			Line:       entry.Line,
			Complexity: entry.Complexity,
			Coverage:   round2(entry.Coverage),
			CRAP:       round2(entry.CRAP),
			Violation:  entry.Violation,
		})
	}

	maxCRAP := maxEntryCRAP(entries)
	document := jsonReport{
		Schema:    1,
		Threshold: res.Threshold,
		Summary: jsonSummary{
			Functions:  len(entries),
			Violations: countViolations(entries),
			MaxCRAP:    round2(maxCRAP),
		},
		Entries: documentEntries,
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

	maxCRAP := maxEntryCRAP(entries)
	summary := fmt.Sprintf("%d functions, %d violations, max CRAP %.2f (threshold %s)",
		len(entries), countViolations(entries), maxCRAP, strconv.FormatFloat(res.Threshold, 'f', -1, 64))
	if _, err := fmt.Fprintln(w, summary); err != nil {
		return fmt.Errorf("write console summary: %w", err)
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

func consoleEntries(entries []score.Entry, top int) []score.Entry {
	printed := make([]score.Entry, 0, len(entries))
	nonViolations := make([]score.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.Violation {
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
	if useColor && entry.Violation {
		line = "\x1b[31m" + line + "\x1b[0m"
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
	Functions  int     `json:"functions"`
	Violations int     `json:"violations"`
	MaxCRAP    float64 `json:"max_crap"`
}

type jsonEntry struct {
	ID         string  `json:"id"`
	File       string  `json:"file"`
	Line       int     `json:"line"`
	Complexity int     `json:"complexity"`
	Coverage   float64 `json:"coverage"`
	CRAP       float64 `json:"crap"`
	Violation  bool    `json:"violation"`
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
		if entry.Violation {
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
