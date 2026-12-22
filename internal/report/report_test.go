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
