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

// UnitInput describes an analyzed function unit.
type UnitInput struct {
	ID         string
	File       string
	Line       int
	Complexity int
}

// StatementStats contains coverage attribution for one unit.
type StatementStats struct {
	Covered int
	Total   int
	Cov     float64
}

// Entry is a scored function.
type Entry struct {
	ID         string  `json:"id"`
	File       string  `json:"file"`
	Line       int     `json:"line"`
	Complexity int     `json:"complexity"`
	Coverage   float64 `json:"coverage"`
	CRAP       float64 `json:"crap"`
	Violation  bool    `json:"violation"`
}

// Summary summarizes a score result.
type Summary struct {
	Functions  int
	Violations int
	MaxCRAP    float64
}

// Result contains the ordered entries and aggregate summary.
type Result struct {
	Schema    int
	Threshold float64
	Summary   Summary
	Entries   []Entry
}

// Evaluate computes CRAP = comp^2 * (1 - cov)^3 + comp and sorts entries.
func Evaluate(units []UnitInput, stats map[string]StatementStats, threshold float64, policy MissingPolicy) (Result, error) {
	entries := make([]Entry, 0, len(units))
	for _, unit := range units {
		stat, found := stats[fmt.Sprintf("%s:%d", unit.File, unit.Line)]
		if !found {
			if policy == MissingSkip {
				continue
			}
			stat.Cov = 0
		}
		coverage := stat.Cov
		if math.IsNaN(coverage) || coverage < 0 || coverage > 1 {
			return Result{}, fmt.Errorf("evaluate %s:%d coverage: %w", unit.File, unit.Line, ErrInvalidCoverage)
		}
		crap := float64(unit.Complexity)*float64(unit.Complexity)*(1-coverage)*(1-coverage)*(1-coverage) + float64(unit.Complexity)
		entries = append(entries, Entry{
			ID:         unit.ID,
			File:       unit.File,
			Line:       unit.Line,
			Complexity: unit.Complexity,
			Coverage:   coverage,
			CRAP:       crap,
			Violation:  crap > threshold,
		})
	}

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

	violations := 0
	maxCRAP := 0.0
	for _, entry := range entries {
		if entry.Violation {
			violations++
		}
		if entry.CRAP > maxCRAP {
			maxCRAP = entry.CRAP
		}
	}

	return Result{
		Schema:    1,
		Threshold: threshold,
		Summary: Summary{
			Functions:  len(entries),
			Violations: violations,
			MaxCRAP:    maxCRAP,
		},
		Entries: entries,
	}, nil
}
