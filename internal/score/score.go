// Package score computes CRAP scores and deterministic score reports.
package score

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// ErrInvalidCoverage indicates a coverage value outside [0, 1].
var ErrInvalidCoverage = errors.New("coverage must be in [0, 1]")

// MissingPolicy controls coverage for units omitted from the coverage profile.
type MissingPolicy string

const (
	// MissingZero assigns zero coverage to units missing from the profile.
	MissingZero MissingPolicy = "zero"
	// MissingSkip omits units missing from the profile.
	MissingSkip MissingPolicy = "skip"
	// Zero is a short alias for MissingZero.
	Zero = MissingZero
	// Skip is a short alias for MissingSkip.
	Skip = MissingSkip
)

// Severity controls whether a CRAP violation fails the gate.
type Severity string

const (
	// SeverityError causes an exit-1 violation.
	SeverityError Severity = "error"
	// SeverityWarning reports a violation without failing the gate.
	SeverityWarning Severity = "warning"
)

// UnitInput describes an analyzed function unit.
type UnitInput struct {
	ID         string
	File       string
	Line       int
	Col        int
	Complexity int
	Threshold  *float64
	Severity   Severity
}

// StatementStats contains coverage attribution for one unit.
type StatementStats struct {
	Covered int
	Total   int
	Cov     float64
}

// Entry is a scored function.
type Entry struct {
	ID         string   `json:"id"`
	File       string   `json:"file"`
	Line       int      `json:"line"`
	Complexity int      `json:"complexity"`
	Coverage   float64  `json:"coverage"`
	CRAP       float64  `json:"crap"`
	Violation  bool     `json:"violation"`
	Baselined  bool     `json:"-"`
	Threshold  float64  `json:"-"`
	Severity   Severity `json:"-"`
}

// UnknownEntry identifies a unit omitted by the missing-coverage skip policy.
type UnknownEntry struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Line int    `json:"line"`
}

// Summary summarizes a score result.
type Summary struct {
	Functions           int
	Violations          int
	Warnings            int
	BaselinedViolations int
	MaxCRAP             float64
	TotalCoverage       *float64
	MinTotalCoverage    *float64
	ChangedCoverage     *float64
	MinChangedCoverage  *float64
}

// Result contains the ordered entries and aggregate summary.
type Result struct {
	Schema           int
	Threshold        float64
	Summary          Summary
	Entries          []Entry
	UncoveredUnknown []UnknownEntry
}

// Evaluate computes CRAP = comp^2 * (1 - cov)^3 + comp and sorts entries.
func Evaluate(units []UnitInput, stats map[string]StatementStats, threshold float64, policy MissingPolicy) (Result, error) {
	entries, uncoveredUnknown, err := evaluateUnits(units, stats, threshold, policy)
	if err != nil {
		return Result{}, err
	}
	sortEntries(entries)
	sortUnknownEntries(uncoveredUnknown)

	summary := summarizeEntries(entries)
	return Result{
		Schema:           1,
		Threshold:        threshold,
		Summary:          summary,
		Entries:          entries,
		UncoveredUnknown: uncoveredUnknown,
	}, nil
}

func evaluateUnits(units []UnitInput, stats map[string]StatementStats, threshold float64, policy MissingPolicy) ([]Entry, []UnknownEntry, error) {
	entries := make([]Entry, 0, len(units))
	uncoveredUnknown := make([]UnknownEntry, 0)
	for _, unit := range units {
		entry, unknown, err := evaluateUnit(unit, stats, threshold, policy)
		if err != nil {
			return nil, nil, err
		}
		if unknown != nil {
			uncoveredUnknown = append(uncoveredUnknown, *unknown)
		} else {
			entries = append(entries, entry)
		}
	}
	return entries, uncoveredUnknown, nil
}

func sortEntries(entries []Entry) {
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

func sortUnknownEntries(uncoveredUnknown []UnknownEntry) {
	sort.Slice(uncoveredUnknown, func(i, j int) bool {
		if uncoveredUnknown[i].File != uncoveredUnknown[j].File {
			return uncoveredUnknown[i].File < uncoveredUnknown[j].File
		}
		if uncoveredUnknown[i].Line != uncoveredUnknown[j].Line {
			return uncoveredUnknown[i].Line < uncoveredUnknown[j].Line
		}
		return uncoveredUnknown[i].ID < uncoveredUnknown[j].ID
	})
}

func summarizeEntries(entries []Entry) Summary {
	violations := 0
	warnings := 0
	maxCRAP := 0.0
	for _, entry := range entries {
		if entry.Violation && entry.Severity != SeverityWarning {
			violations++
		}
		if entry.Violation && entry.Severity == SeverityWarning {
			warnings++
		}
		if entry.CRAP > maxCRAP {
			maxCRAP = entry.CRAP
		}
	}
	return Summary{
		Functions:  len(entries),
		Violations: violations,
		Warnings:   warnings,
		MaxCRAP:    maxCRAP,
	}
}

func evaluateUnit(unit UnitInput, stats map[string]StatementStats, threshold float64, policy MissingPolicy) (Entry, *UnknownEntry, error) {
	key := fmt.Sprintf("%s:%d", unit.File, unit.Line)
	if unit.Col > 0 {
		key = fmt.Sprintf("%s:%d:%d", unit.File, unit.Line, unit.Col)
	}
	stat, found := stats[key]
	if !found {
		if policy == MissingSkip {
			return Entry{}, &UnknownEntry{ID: unit.ID, File: unit.File, Line: unit.Line}, nil
		}
		stat.Cov = 0
	}
	coverage := stat.Cov
	if math.IsNaN(coverage) || coverage < 0 || coverage > 1 {
		return Entry{}, nil, fmt.Errorf("evaluate %s:%d coverage: %w", unit.File, unit.Line, ErrInvalidCoverage)
	}
	crap := float64(unit.Complexity)*float64(unit.Complexity)*(1-coverage)*(1-coverage)*(1-coverage) + float64(unit.Complexity)
	effectiveThreshold := threshold
	if unit.Threshold != nil {
		effectiveThreshold = *unit.Threshold
	}
	severity := unit.Severity
	if severity == "" {
		severity = SeverityError
	}
	return Entry{
		ID:         unit.ID,
		File:       unit.File,
		Line:       unit.Line,
		Complexity: unit.Complexity,
		Coverage:   coverage,
		CRAP:       crap,
		Violation:  crap > effectiveThreshold,
		Threshold:  effectiveThreshold,
		Severity:   severity,
	}, nil, nil
}
