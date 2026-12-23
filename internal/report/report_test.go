package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sh4d3x-ai/crap4go/internal/score"
)

func TestWriteJSON(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Schema:    1,
		Threshold: 30.123456,
		Summary:   score.Summary{Functions: 2, Violations: 1, MaxCRAP: 31.126},
		Entries: []score.Entry{
			{ID: "pkg.Bad", File: "b.go", Line: 4, Complexity: 6, Coverage: 0.33333, CRAP: 31.126, Violation: true},
			{ID: "pkg.Ok", File: "a.go", Line: 2, Complexity: 1, Coverage: 1, CRAP: 1, Violation: false},
		},
	}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	var document map[string]any
	if err := json.Unmarshal(buf.Bytes(), &document); err != nil {
		t.Fatalf("Write() invalid JSON: %v", err)
	}
	if document["schema"] != float64(1) {
		t.Errorf("schema = %v, want 1", document["schema"])
	}
	summary := document["summary"].(map[string]any)
	if summary["functions"] != float64(2) {
		t.Errorf("summary.functions = %v, want 2", summary["functions"])
	}
	if summary["violations"] != float64(1) {
		t.Errorf("summary.violations = %v, want 1", summary["violations"])
	}
	if summary["max_crap"] != 31.13 {
		t.Errorf("summary.max_crap = %v, want 31.13", summary["max_crap"])
	}
	if document["threshold"] != 30.123456 {
		t.Errorf("threshold = %v, want 30.123456", document["threshold"])
	}
	entries := document["entries"].([]any)
	if entries[0].(map[string]any)["crap"] != 31.13 {
		t.Errorf("crap = %v, want 31.13", entries[0].(map[string]any)["crap"])
	}
	if strings.Contains(buf.String(), "\u001b") {
		t.Error("JSON unexpectedly contains ANSI color")
	}
}

func TestWriteBaselinedFields(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Schema:    1,
		Threshold: 30,
		Summary:   score.Summary{Functions: 1, Violations: 0, BaselinedViolations: 1, MaxCRAP: 12.345},
		Entries: []score.Entry{{
			ID: "pkg.F", File: "p/a.go", Line: 20, Complexity: 3,
			Coverage: 0.5, CRAP: 12.345, Violation: true, Baselined: true,
		}},
	}

	var jsonOutput bytes.Buffer
	if err := Write(&jsonOutput, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write(JSON) error = %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(jsonOutput.Bytes(), &document); err != nil {
		t.Fatalf("invalid baselined JSON: %v", err)
	}
	summary := document["summary"].(map[string]any)
	if summary["violations"] != float64(0) || summary["baselined_violations"] != float64(1) {
		t.Fatalf("baselined summary = %#v", summary)
	}
	entry := document["entries"].([]any)[0].(map[string]any)
	if entry["baselined"] != true {
		t.Fatalf("baselined entry = %#v", entry)
	}

	var consoleOutput bytes.Buffer
	if err := Write(&consoleOutput, res, WriteOptions{Format: FormatConsole, NoColor: true}); err != nil {
		t.Fatalf("Write(console) error = %v", err)
	}
	if !strings.Contains(consoleOutput.String(), "[baselined]") {
		t.Fatalf("console missing [baselined]:\n%s", consoleOutput.String())
	}
	if strings.Contains(consoleOutput.String(), "1 violations") {
		t.Fatalf("console counted baselined entry as active violation:\n%s", consoleOutput.String())
	}
}

func TestConsoleEntriesBaselinedTailPlacement(t *testing.T) {
	t.Parallel()
	entries := []score.Entry{
		{ID: "pkg.Base", CRAP: 40, Violation: true, Baselined: true},
		{ID: "pkg.Active", CRAP: 50, Violation: true},
		{ID: "pkg.Ok", CRAP: 1, Violation: false},
	}
	got := consoleEntries(entries, 10)
	if len(got) != 3 {
		t.Fatalf("console entries = %d, want 3", len(got))
	}
	if got[0].ID != "pkg.Active" {
		t.Fatalf("first console entry = %q, want active violation", got[0].ID)
	}
	if got[1].ID != "pkg.Base" || got[2].ID != "pkg.Ok" {
		t.Fatalf("baselined/non-violating tail = %#v", got)
	}
}

func TestWriteJSONEmptyEntriesAndDeterminism(t *testing.T) {
	t.Parallel()

	res := score.Result{Schema: 1, Threshold: 12.345678}
	var empty bytes.Buffer
	if err := Write(&empty, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() empty error = %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(empty.Bytes(), &document); err != nil {
		t.Fatalf("invalid empty JSON: %v", err)
	}
	entries, ok := document["entries"].([]any)
	if !ok || len(entries) != 0 {
		t.Errorf("entries = %#v, want []", document["entries"])
	}

	res.Entries = []score.Entry{
		{ID: "b", File: "b.go", Line: 2, CRAP: 2},
		{ID: "a", File: "a.go", Line: 1, CRAP: 3},
		{ID: "c", File: "c.go", Line: 3, CRAP: 2},
	}
	var first, second bytes.Buffer
	if err := Write(&first, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() first error = %v", err)
	}
	res.Entries[0], res.Entries[2] = res.Entries[2], res.Entries[0]
	if err := Write(&second, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() second error = %v", err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Errorf("JSON is not deterministic:\nfirst:\n%s\nsecond:\n%s", first.Bytes(), second.Bytes())
	}
}

func TestWriteJSONUncoveredUnknown(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Schema:    1,
		Threshold: 30,
		UncoveredUnknown: []score.UnknownEntry{
			{ID: "pkg.Z", File: "z.go", Line: 9},
			{ID: "pkg.A", File: "a.go", Line: 12},
		},
	}
	var first, second bytes.Buffer
	if err := Write(&first, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() first error = %v", err)
	}
	res.UncoveredUnknown[0], res.UncoveredUnknown[1] = res.UncoveredUnknown[1], res.UncoveredUnknown[0]
	if err := Write(&second, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() second error = %v", err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Errorf("JSON with uncovered_unknown is not deterministic:\nfirst:\n%s\nsecond:\n%s", first.Bytes(), second.Bytes())
	}

	var document map[string]any
	if err := json.Unmarshal(first.Bytes(), &document); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	unknown := document["uncovered_unknown"].([]any)
	if got := unknown[0].(map[string]any)["id"]; got != "pkg.A" {
		t.Errorf("first uncovered unknown id = %v, want pkg.A", got)
	}

	res.UncoveredUnknown = nil
	var empty bytes.Buffer
	if err := Write(&empty, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write() empty error = %v", err)
	}
	if strings.Contains(empty.String(), "uncovered_unknown") {
		t.Errorf("empty uncovered_unknown was not omitted: %s", empty.String())
	}
}

func TestWriteConsoleUncoveredUnknown(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Schema:    1,
		Threshold: 30,
		UncoveredUnknown: []score.UnknownEntry{
			{ID: "pkg.Z", File: "z.go", Line: 9},
			{ID: "pkg.A", File: "example.com/m/p.F", Line: 12},
		},
		Summary: score.Summary{},
	}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatConsole}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	text := buf.String()
	if !strings.Contains(text, "uncovered-unknown: pkg.A · example.com/m/p.F:12") {
		t.Errorf("console missing uncovered-unknown line:\n%s", text)
	}
	if strings.Index(text, "pkg.A") > strings.Index(text, "pkg.Z") {
		t.Errorf("console uncovered_unknown order is not deterministic:\n%s", text)
	}

	res.UncoveredUnknown = nil
	buf.Reset()
	if err := Write(&buf, res, WriteOptions{Format: FormatConsole}); err != nil {
		t.Fatalf("Write() empty error = %v", err)
	}
	if strings.Contains(buf.String(), "uncovered-unknown") {
		t.Errorf("console unexpectedly printed empty uncovered_unknown:\n%s", buf.String())
	}
}

func TestWriteConsoleViolationsAndTop(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Schema:    1,
		Threshold: 30.123456,
		Summary:   score.Summary{Functions: 3, Violations: 1, MaxCRAP: 31.126},
		Entries: []score.Entry{
			{ID: "pkg.Ok", File: "a.go", Line: 2, Complexity: 1, Coverage: 1, CRAP: 1},
			{ID: "pkg.Bad", File: "b.go", Line: 4, Complexity: 6, Coverage: 0.33333, CRAP: 31.126, Violation: true},
			{ID: "pkg.Mid", File: "c.go", Line: 3, Complexity: 3, Coverage: 0.5, CRAP: 3.375},
		},
	}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatConsole, Top: 1}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	text := buf.String()
	if !strings.Contains(text, "pkg.Bad") || !strings.Contains(text, "pkg.Mid") {
		t.Errorf("console missing expected entries:\n%s", text)
	}
	if strings.Contains(text, "pkg.Ok") {
		t.Errorf("console unexpectedly includes tail beyond top:\n%s", text)
	}
	if !strings.Contains(text, "b.go:4") || !strings.Contains(text, "3 functions") {
		t.Errorf("console format/summary missing:\n%s", text)
	}
	if !strings.Contains(text, "threshold 30.123456") {
		t.Errorf("console threshold rounded unexpectedly:\n%s", text)
	}
}

func TestWriteTotalCoverageFields(t *testing.T) {
	t.Parallel()

	total := 80.126
	minimum := 90.0
	res := score.Result{
		Schema:    1,
		Threshold: 30,
		Summary: score.Summary{
			Functions: 1, Violations: 0, MaxCRAP: 1,
			TotalCoverage: &total, MinTotalCoverage: &minimum,
		},
	}
	var jsonOutput bytes.Buffer
	if err := Write(&jsonOutput, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write(JSON) error = %v", err)
	}
	var document struct {
		Summary map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(jsonOutput.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Summary["total_coverage"] != 80.13 {
		t.Errorf("total_coverage = %v, want 80.13", document.Summary["total_coverage"])
	}
	if document.Summary["min_total_coverage"] != 90.0 {
		t.Errorf("min_total_coverage = %v, want 90", document.Summary["min_total_coverage"])
	}

	var consoleOutput bytes.Buffer
	if err := Write(&consoleOutput, res, WriteOptions{Format: FormatConsole}); err != nil {
		t.Fatalf("Write(console) error = %v", err)
	}
	if !strings.Contains(consoleOutput.String(), "total coverage: 80.13% (minimum 90.00%)") {
		t.Errorf("console missing total coverage line:\n%s", consoleOutput.String())
	}
}

func TestWriteChangedCoverageFields(t *testing.T) {
	t.Parallel()

	changed := 87.654
	minimum := 90.126
	res := score.Result{
		Schema:    1,
		Threshold: 30,
		Summary: score.Summary{
			Functions: 1, Violations: 0, MaxCRAP: 1,
			ChangedCoverage: &changed, MinChangedCoverage: &minimum,
		},
	}

	var jsonOutput bytes.Buffer
	if err := Write(&jsonOutput, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write(JSON) error = %v", err)
	}
	var document struct {
		Summary map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(jsonOutput.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Summary["changed_coverage"] != 87.65 {
		t.Errorf("changed_coverage = %v, want 87.65", document.Summary["changed_coverage"])
	}
	if document.Summary["min_changed_coverage"] != 90.13 {
		t.Errorf("min_changed_coverage = %v, want 90.13", document.Summary["min_changed_coverage"])
	}

	var consoleOutput bytes.Buffer
	if err := Write(&consoleOutput, res, WriteOptions{Format: FormatConsole, NoColor: true}); err != nil {
		t.Fatalf("Write(console) error = %v", err)
	}
	text := consoleOutput.String()
	summaryIndex := strings.Index(text, "max CRAP")
	changedIndex := strings.Index(text, "changed-line coverage:")
	if summaryIndex < 0 || changedIndex < 0 || changedIndex <= summaryIndex {
		t.Errorf("console changed-line line is missing or misplaced:\n%s", text)
	}
	if !strings.Contains(text, "changed-line coverage: 87.65% (minimum 90.13%)") {
		t.Errorf("console missing changed-line coverage line:\n%s", text)
	}
}

func TestWriteChangedCoverageUnset(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Schema:    1,
		Threshold: 30,
		Summary:   score.Summary{Functions: 1, Violations: 0, MaxCRAP: 1},
	}

	var jsonOutput bytes.Buffer
	if err := Write(&jsonOutput, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write(JSON) error = %v", err)
	}
	var document struct {
		Summary map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(jsonOutput.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if _, ok := document.Summary["changed_coverage"]; ok {
		t.Errorf("default JSON contains changed_coverage: %s", jsonOutput.String())
	}
	if _, ok := document.Summary["min_changed_coverage"]; ok {
		t.Errorf("default JSON contains min_changed_coverage: %s", jsonOutput.String())
	}

	var consoleOutput bytes.Buffer
	if err := Write(&consoleOutput, res, WriteOptions{Format: FormatConsole, NoColor: true}); err != nil {
		t.Fatalf("Write(console) error = %v", err)
	}
	if strings.Contains(consoleOutput.String(), "changed-line coverage") ||
		strings.Contains(consoleOutput.String(), "(minimum ") {
		t.Errorf("console unexpectedly contains changed-line coverage:\n%s", consoleOutput.String())
	}
}

func TestWriteNegativeTop(t *testing.T) {
	t.Parallel()

	err := Write(&bytes.Buffer{}, score.Result{}, WriteOptions{Format: FormatConsole, Top: -1})
	if err == nil {
		t.Fatal("Write() error = nil, want negative Top error")
	}
	if !errors.Is(err, ErrNegativeTop) {
		t.Errorf("Write() error = %v, want errors.Is(ErrNegativeTop)", err)
	}
}

func TestUseColorBranches(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	res := score.Result{Entries: []score.Entry{{ID: "bad", File: "b.go", Line: 1, CRAP: 2, Violation: true}}}

	tests := []struct {
		name  string
		env   *string
		opts  WriteOptions
		color bool
	}{
		{name: "TTY on", opts: WriteOptions{Format: FormatConsole, TTY: true}, color: true},
		{name: "TTY off", opts: WriteOptions{Format: FormatConsole}, color: false},
		{name: "NO_COLOR set", env: ptr(""), opts: WriteOptions{Format: FormatConsole, TTY: true}, color: false},
		{name: "NoColor true", opts: WriteOptions{Format: FormatConsole, TTY: true, NoColor: true}, color: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.env == nil {
				if err := os.Unsetenv("NO_COLOR"); err != nil {
					t.Fatalf("Unsetenv(NO_COLOR) error = %v", err)
				}
			} else {
				t.Setenv("NO_COLOR", *tt.env)
			}
			var buf bytes.Buffer
			if err := Write(&buf, res, tt.opts); err != nil {
				t.Fatalf("Write() error = %v", err)
			}
			if got := strings.Contains(buf.String(), "\x1b[31m"); got != tt.color {
				t.Errorf("color present = %v, want %v: %q", got, tt.color, buf.String())
			}
		})
	}
}

func ptr(value string) *string {
	return &value
}

func TestWriteGitHubAnnotations(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Threshold: 30,
		Entries: []score.Entry{
			{ID: "pkg.Ok", File: "a.go", Line: 2, Complexity: 1, Coverage: 1, CRAP: 1},
			{ID: "pkg.B", File: "b.go", Line: 7, Complexity: 6, Coverage: 0.25, CRAP: 50, Violation: true},
			{ID: "pkg.A", File: "a.go", Line: 9, Complexity: 5, Coverage: 0, CRAP: 40, Violation: true},
			{ID: "pkg.Z", File: "z.go", Line: 3, Complexity: 7, Coverage: 0, CRAP: 50, Violation: true},
		},
	}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatGitHub}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	want := "::error file=b.go,line=7,title=CRAP violation::pkg.B CRAP 50 exceeds threshold 30 (complexity=6, coverage=25%25)\n" +
		"::error file=z.go,line=3,title=CRAP violation::pkg.Z CRAP 50 exceeds threshold 30 (complexity=7, coverage=0%25)\n" +
		"::error file=a.go,line=9,title=CRAP violation::pkg.A CRAP 40 exceeds threshold 30 (complexity=5, coverage=0%25)\n"
	if buf.String() != want {
		t.Errorf("GitHub annotations:\n got:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestWriteGitHubNoViolations(t *testing.T) {
	t.Parallel()

	res := score.Result{Threshold: 30, Entries: []score.Entry{
		{ID: "pkg.Ok", File: "a.go", Line: 2, Complexity: 1, Coverage: 1, CRAP: 1},
	}}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatGitHub}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("GitHub output = %q, want empty", buf.String())
	}
}

func TestWriteGitHubEscaping(t *testing.T) {
	t.Parallel()

	res := score.Result{Threshold: 30, Entries: []score.Entry{
		{ID: "pkg:One,%\r\nTwo", File: "dir:a,b%\r\n.go", Line: 4, Complexity: 3, Coverage: 0.25, CRAP: 31, Violation: true},
	}}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatGitHub}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	want := "::error file=dir%3Aa%2Cb%25%0D%0A.go,line=4,title=CRAP violation::pkg:One,%25%0D%0ATwo CRAP 31 exceeds threshold 30 (complexity=3, coverage=25%25)\n"
	if buf.String() != want {
		t.Errorf("escaped GitHub output:\n got: %q\nwant: %q", buf.String(), want)
	}
}

func TestWriteConsoleSeverityColors(t *testing.T) {
	t.Parallel()

	res := score.Result{Entries: []score.Entry{
		{ID: "pkg.Error", File: "error.go", Line: 1, Complexity: 2, Coverage: 0, CRAP: 6, Violation: true, Severity: score.SeverityError},
		{ID: "pkg.Warn", File: "warn.go", Line: 2, Complexity: 2, Coverage: 0, CRAP: 6, Violation: true, Severity: score.SeverityWarning},
	}}
	var buf bytes.Buffer
	if err := Write(&buf, res, WriteOptions{Format: FormatConsole, TTY: true}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if !strings.Contains(buf.String(), "\x1b[31m") {
		t.Errorf("console output missing red ANSI for error: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "\x1b[33m[warn]") {
		t.Errorf("console output missing yellow ANSI for warning: %q", buf.String())
	}
}

func TestWriteWarningViolation(t *testing.T) {
	t.Parallel()

	res := score.Result{
		Threshold: 30,
		Summary:   score.Summary{Functions: 1, Violations: 0, Warnings: 1},
		Entries: []score.Entry{{
			ID: "pkg.Warn", File: "p/a.go", Line: 3, Complexity: 4,
			Coverage: 0, CRAP: 20, Violation: true,
			Threshold: 10, Severity: score.SeverityWarning,
		}},
	}

	var console bytes.Buffer
	if err := Write(&console, res, WriteOptions{Format: FormatConsole}); err != nil {
		t.Fatalf("Write(console) error = %v", err)
	}
	if !strings.Contains(console.String(), "[warn]") || !strings.Contains(console.String(), "1 warnings") {
		t.Errorf("console warning output:\n%s", console.String())
	}

	var jsonOutput bytes.Buffer
	if err := Write(&jsonOutput, res, WriteOptions{Format: FormatJSON}); err != nil {
		t.Fatalf("Write(json) error = %v", err)
	}
	var document struct {
		Summary struct {
			Violations int `json:"violations"`
			Warnings   int `json:"warnings"`
		} `json:"summary"`
		Entries []struct {
			Threshold float64 `json:"threshold"`
			Severity  string  `json:"severity"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(jsonOutput.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Summary.Violations != 0 || document.Summary.Warnings != 1 {
		t.Errorf("JSON summary = %+v, want 0 violations/1 warnings", document.Summary)
	}
	if document.Entries[0].Threshold != 10 || document.Entries[0].Severity != "warning" {
		t.Errorf("JSON entry threshold/severity = %v/%q, want 10/warning", document.Entries[0].Threshold, document.Entries[0].Severity)
	}

	var github bytes.Buffer
	if err := Write(&github, res, WriteOptions{Format: FormatGitHub}); err != nil {
		t.Fatalf("Write(github) error = %v", err)
	}
	wantGitHub := "::warning file=p/a.go,line=3,title=CRAP warning::pkg.Warn CRAP 20 exceeds threshold 10 (complexity=4, coverage=0%25)\n"
	if github.String() != wantGitHub {
		t.Errorf("GitHub warning:\n got: %q\nwant: %q", github.String(), wantGitHub)
	}
}
