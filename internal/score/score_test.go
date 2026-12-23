package score

import (
	"math"
	"testing"
)

func TestEvaluateSameLineDistinctCol(t *testing.T) {
	t.Parallel()

	units := []UnitInput{
		{ID: "pkg.A", File: "a.go", Line: 2, Col: 1, Complexity: 1},
		{ID: "pkg.B", File: "a.go", Line: 2, Col: 28, Complexity: 1},
	}
	stats := map[string]StatementStats{
		"a.go:2:1":  {Cov: 1},
		"a.go:2:28": {Cov: 0},
	}
	got, err := Evaluate(units, stats, 10, MissingZero)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	for _, entry := range got.Entries {
		if entry.ID == "pkg.A" && entry.Coverage != 1 {
			t.Errorf("pkg.A coverage = %v, want 1", entry.Coverage)
		}
		if entry.ID == "pkg.B" && entry.Coverage != 0 {
			t.Errorf("pkg.B coverage = %v, want 0", entry.Coverage)
		}
	}
}

func TestEvaluate(t *testing.T) {
	t.Parallel()

	units := []UnitInput{
		{ID: "pkg.A", File: "a.go", Line: 10, Complexity: 7},
		{ID: "pkg.B", File: "b.go", Line: 2, Complexity: 3},
		{ID: "pkg.C", File: "c.go", Line: 1, Complexity: 2},
		{ID: "pkg.D", File: "d.go", Line: 1, Complexity: 3},
	}
	stats := map[string]StatementStats{
		"a.go:10": {Cov: 0.42},
		"b.go:2":  {Cov: 1},
		"d.go:1":  {Cov: 0},
	}

	got, err := Evaluate(units, stats, 10, MissingSkip)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}

	if len(got.Entries) != 3 {
		t.Fatalf("Evaluate() entries = %d, want 3", len(got.Entries))
	}
	if got.Entries[0].ID != "pkg.A" {
		t.Errorf("first entry = %q, want pkg.A", got.Entries[0].ID)
	}
	if got.Entries[1].ID != "pkg.D" {
		t.Errorf("second entry = %q, want pkg.D", got.Entries[1].ID)
	}
	for _, entry := range got.Entries {
		if entry.ID == "pkg.A" {
			want := 49*(1-0.42)*(1-0.42)*(1-0.42) + 7
			if math.Abs(entry.CRAP-want) > 1e-12 {
				t.Errorf("pkg.A CRAP = %v, want %v", entry.CRAP, want)
			}
			if entry.Violation != (want > 10) {
				t.Errorf("pkg.A violation = %v, want %v", entry.Violation, want > 10)
			}
		}
	}
	if got.Summary.Violations != 2 {
		t.Errorf("violations = %d, want 2", got.Summary.Violations)
	}
}

func TestEvaluateMissingPoliciesAndStrictThreshold(t *testing.T) {
	t.Parallel()

	units := []UnitInput{
		{ID: "Missing", File: "a.go", Line: 1, Complexity: 1},
		{ID: "Boundary", File: "b.go", Line: 1, Complexity: 4},
	}

	zero, err := Evaluate(units, nil, 20, MissingZero)
	if err != nil {
		t.Fatalf("Evaluate() zero policy error = %v", err)
	}
	if len(zero.Entries) != 2 {
		t.Fatalf("zero policy entries = %d, want 2", len(zero.Entries))
	}
	for _, entry := range zero.Entries {
		if entry.Coverage != 0 && entry.ID == "Missing" {
			t.Errorf("missing coverage = %v, want 0", entry.Coverage)
		}
	}

	skip, err := Evaluate(units, nil, 20, MissingSkip)
	if err != nil {
		t.Fatalf("Evaluate() skip policy error = %v", err)
	}
	if len(skip.Entries) != 0 {
		t.Errorf("skip policy entries = %d, want 0", len(skip.Entries))
	}

	boundaryStats := map[string]StatementStats{"b.go:1": {Cov: 0.5}}
	boundary, err := Evaluate(units[1:], boundaryStats, 6, MissingZero)
	if err != nil {
		t.Fatalf("Evaluate() boundary error = %v", err)
	}
	if boundary.Entries[0].Violation {
		t.Error("strict threshold incorrectly marked equality as violation")
	}
}

func TestEvaluateMissingSkipRecordsUncoveredUnknown(t *testing.T) {
	t.Parallel()

	units := []UnitInput{
		{ID: "pkg.Z", File: "z.go", Line: 9, Complexity: 10},
		{ID: "pkg.A", File: "a.go", Line: 12, Complexity: 10},
		{ID: "pkg.B", File: "a.go", Line: 12, Complexity: 10},
		{ID: "pkg.M", File: "m.go", Line: 3, Complexity: 10},
	}

	got, err := Evaluate(units, nil, 30, MissingSkip)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if len(got.Entries) != 0 {
		t.Errorf("Entries = %d, want 0", len(got.Entries))
	}
	if got.Summary.Functions != 0 || got.Summary.Violations != 0 || got.Summary.MaxCRAP != 0 {
		t.Errorf("Summary = %+v, want zero summary", got.Summary)
	}
	want := []UnknownEntry{
		{ID: "pkg.A", File: "a.go", Line: 12},
		{ID: "pkg.B", File: "a.go", Line: 12},
		{ID: "pkg.M", File: "m.go", Line: 3},
		{ID: "pkg.Z", File: "z.go", Line: 9},
	}
	if len(got.UncoveredUnknown) != len(want) {
		t.Fatalf("UncoveredUnknown = %+v, want %+v", got.UncoveredUnknown, want)
	}
	for i := range want {
		if got.UncoveredUnknown[i] != want[i] {
			t.Errorf("UncoveredUnknown[%d] = %+v, want %+v", i, got.UncoveredUnknown[i], want[i])
		}
	}
}

func TestEvaluateSameIDInDifferentFilesUsesDistinctCoverage(t *testing.T) {
	t.Parallel()

	units := []UnitInput{
		{ID: "pkg.Twin", File: "foo_linux.go", Line: 10, Complexity: 5},
		{ID: "pkg.Twin", File: "foo_windows.go", Line: 10, Complexity: 5},
	}
	stats := map[string]StatementStats{
		"foo_linux.go:10":   {Cov: 1},
		"foo_windows.go:10": {Cov: 0},
	}

	got, err := Evaluate(units, stats, 10, MissingSkip)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if len(got.Entries) != 2 {
		t.Fatalf("Evaluate() entries = %d, want 2", len(got.Entries))
	}
	var linux, windows Entry
	for _, entry := range got.Entries {
		if entry.File == "foo_linux.go" {
			linux = entry
		}
		if entry.File == "foo_windows.go" {
			windows = entry
		}
	}
	if linux.Coverage != 1 {
		t.Errorf("linux coverage = %v, want 1", linux.Coverage)
	}
	if windows.Coverage != 0 {
		t.Errorf("windows coverage = %v, want 0", windows.Coverage)
	}
	if linux.CRAP == windows.CRAP {
		t.Errorf("same-ID twins unexpectedly have identical CRAP: %v", linux.CRAP)
	}
}

func TestEvaluateRejectsInvalidCoverage(t *testing.T) {
	t.Parallel()

	for name, cov := range map[string]float64{
		"NaN":      math.NaN(),
		"negative": -0.01,
		"greater":  1.01,
	} {
		t.Run(name, func(t *testing.T) {
			units := []UnitInput{{ID: "pkg.F", File: "f.go", Line: 1, Complexity: 1}}
			stats := map[string]StatementStats{"f.go:1": {Cov: cov}}
			_, err := Evaluate(units, stats, 10, MissingZero)
			if err == nil {
				t.Fatal("Evaluate() error = nil, want invalid coverage error")
			}
		})
	}
}

func TestEvaluatePerUnitThresholdAndWarningSeverity(t *testing.T) {
	t.Parallel()

	warningThreshold := 6.0
	errorThreshold := 30.0
	units := []UnitInput{
		{ID: "pkg.Warning", File: "p/a.go", Line: 1, Complexity: 4, Threshold: &warningThreshold, Severity: SeverityWarning},
		{ID: "pkg.Error", File: "p/b.go", Line: 1, Complexity: 5, Threshold: &errorThreshold, Severity: SeverityError},
		{ID: "pkg.Default", File: "p/c.go", Line: 1, Complexity: 3},
	}
	stats := map[string]StatementStats{
		"p/a.go:1": {Cov: 0},
		"p/b.go:1": {Cov: 0},
		"p/c.go:1": {Cov: 0},
	}
	got, err := Evaluate(units, stats, 10, MissingZero)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	byID := make(map[string]Entry)
	for _, entry := range got.Entries {
		byID[entry.ID] = entry
	}
	if !byID["pkg.Warning"].Violation || byID["pkg.Warning"].Severity != SeverityWarning {
		t.Errorf("warning entry = %+v, want violation and warning severity", byID["pkg.Warning"])
	}
	if byID["pkg.Error"].Violation || byID["pkg.Error"].Severity != SeverityError {
		t.Errorf("error boundary entry = %+v, want strict threshold equality and error severity", byID["pkg.Error"])
	}
	if byID["pkg.Default"].Threshold != 10 || byID["pkg.Default"].Severity != SeverityError {
		t.Errorf("default entry = %+v, want threshold 10 severity error", byID["pkg.Default"])
	}
	if got.Summary.Violations != 1 || got.Summary.Warnings != 1 {
		t.Errorf("summary = %+v, want 1 violation and 1 warning", got.Summary)
	}
}
