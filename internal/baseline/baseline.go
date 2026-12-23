// Package baseline implements deterministic CRAP baselines.
package baseline

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/sh4d3x-ai/crap4go/internal/score"
)

// Baseline is the on-disk baseline document.
type Baseline struct {
	Schema  int     `json:"schema"`
	Entries []Entry `json:"entries"`
}

// Entry is one baseline violation.
type Entry struct {
	ID         string  `json:"id"`
	File       string  `json:"file"`
	CRAP       float64 `json:"crap"`
	Complexity int     `json:"complexity"`
	Coverage   float64 `json:"coverage"`
}

// Load reads a baseline document from fsys.
func Load(fsys fs.FS, path string) (Baseline, error) {
	data, err := fs.ReadFile(fsys, path)
	if err != nil {
		return Baseline{}, err
	}
	var base Baseline
	if err := json.Unmarshal(data, &base); err != nil {
		return Baseline{}, fmt.Errorf("decode baseline: %w", err)
	}
	if base.Schema != 1 {
		return Baseline{}, fmt.Errorf("baseline schema must be 1")
	}
	return base, nil
}

// Write atomically writes violations from result as a deterministic baseline.
func Write(path string, result score.Result) error {
	if err := checkWriteSymlink(path); err != nil {
		return err
	}
	base := baselineFromResult(result)
	data, err := json.MarshalIndent(base, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return replaceFile(path, data)
}

func baselineFromResult(result score.Result) Baseline {
	entries := make([]Entry, 0)
	for _, entry := range result.Entries {
		if entry.Violation {
			entries = append(entries, Entry{
				ID: entry.ID, File: filepath.ToSlash(entry.File), CRAP: round2(entry.CRAP),
				Complexity: entry.Complexity, Coverage: round2(entry.Coverage),
			})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].File != entries[j].File {
			return entries[i].File < entries[j].File
		}
		return entries[i].ID < entries[j].ID
	})
	return Baseline{Schema: 1, Entries: entries}
}

func replaceFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		_ = temp.Close()
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := checkWriteSymlink(path); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func checkWriteSymlink(path string) error {
	info, err := os.Lstat(path)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Apply marks matching unchanged or improved violations as baselined.
func Apply(result score.Result, base Baseline) score.Result {
	result.Entries = append([]score.Entry(nil), result.Entries...)
	byID := make(map[string]Entry, len(base.Entries))
	for _, entry := range base.Entries {
		byID[entry.ID] = entry
	}
	baselined := 0
	violations := 0
	warnings := 0
	for i := range result.Entries {
		entry := &result.Entries[i]
		if !entry.Violation {
			continue
		}
		baseEntry, found := byID[entry.ID]
		if found && round2(entry.CRAP) <= round2(baseEntry.CRAP) {
			entry.Baselined = true
			baselined++
			continue
		}
		if entry.Severity == score.SeverityWarning {
			warnings++
		} else {
			violations++
		}
	}
	result.Summary.Violations = violations
	result.Summary.Warnings = warnings
	result.Summary.BaselinedViolations = baselined
	return result
}

func round2(value float64) float64 {
	rounded := math.Round(value*100) / 100
	if rounded == 0 {
		return 0
	}
	return rounded
}
