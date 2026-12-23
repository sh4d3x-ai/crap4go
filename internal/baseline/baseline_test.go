package baseline

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sh4d3x-ai/crap4go/internal/score"
)

func TestBaselineWriteDeterministic(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	second := filepath.Join(dir, "second.json")
	result := score.Result{Entries: []score.Entry{
		{ID: "pkg.Z", File: "z.go", Line: 9, Complexity: 4, Coverage: 0.25, CRAP: 12.345, Violation: true},
		{ID: "pkg.A", File: "a.go", Line: 3, Complexity: 2, Coverage: 0.5, CRAP: 2.5, Violation: true},
	}}

	if err := Write(first, result); err != nil {
		t.Fatalf("Write(first) error = %v", err)
	}
	if err := Write(second, result); err != nil {
		t.Fatalf("Write(second) error = %v", err)
	}
	got, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, again) {
		t.Fatalf("baseline writes differ:\n%s\n%s", got, again)
	}
	if bytes.Contains(got, []byte("timestamp")) || bytes.Contains(got, []byte(dir)) {
		t.Fatalf("baseline contains nondeterministic or absolute data: %s", got)
	}
	assertBaselineMode(t, first)
	if !strings.Contains(string(got), `"schema": 1`) {
		t.Fatalf("baseline missing schema: %s", got)
	}

	loaded, err := Load(fstest.MapFS{"baseline.json": &fstest.MapFile{Data: got, Mode: 0o600}}, "baseline.json")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Entries) != 2 {
		t.Fatalf("Load entries = %d, want 2", len(loaded.Entries))
	}
	if loaded.Entries[0].File != "a.go" || loaded.Entries[1].File != "z.go" {
		t.Fatalf("entries not sorted by file: %#v", loaded.Entries)
	}
}

// assertBaselineMode checks Unix permission bits; Windows only exposes the read-only bit through Chmod.
func assertBaselineMode(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("baseline mode = %o, want 600", info.Mode().Perm())
	}
}

func TestBaselineApplySuppressesUnchanged(t *testing.T) {
	base := Baseline{Schema: 1, Entries: []Entry{
		{ID: "pkg.F", File: "p/a.go", CRAP: 10.126, Complexity: 3, Coverage: 0.2},
	}}
	result := score.Result{
		Summary: score.Summary{Functions: 1, Violations: 1},
		Entries: []score.Entry{
			{ID: "pkg.F", File: "p/a.go", Line: 20, CRAP: 10.124, Complexity: 3, Coverage: 0.2, Violation: true},
		},
	}

	got := Apply(result, base)
	if !got.Entries[0].Baselined {
		t.Fatal("unchanged violation was not marked baselined")
	}
	if got.Summary.Violations != 0 || got.Summary.BaselinedViolations != 1 {
		t.Fatalf("summary violations=%d baselined=%d", got.Summary.Violations, got.Summary.BaselinedViolations)
	}
}

func TestBaselineApplyFailsNewAndWorsened(t *testing.T) {
	base := Baseline{Schema: 1, Entries: []Entry{
		{ID: "pkg.Old", File: "old.go", CRAP: 10.12},
	}}
	result := score.Result{
		Summary: score.Summary{Functions: 3, Violations: 3},
		Entries: []score.Entry{
			{ID: "pkg.New", File: "new.go", CRAP: 11, Violation: true},
			{ID: "pkg.Old", File: "old.go", CRAP: 10.13, Violation: true},
			{ID: "pkg.OldEqual", File: "old.go", CRAP: 9, Violation: true},
		},
	}

	got := Apply(result, base)
	for _, entry := range got.Entries {
		if entry.ID == "pkg.New" || entry.ID == "pkg.Old" {
			if entry.Baselined {
				t.Errorf("%s unexpectedly baselined", entry.ID)
			}
		}
	}
	if got.Summary.Violations != 3 {
		t.Fatalf("violations = %d, want 3", got.Summary.Violations)
	}
}

func TestBaselineApplySurvivesLineShift(t *testing.T) {
	base := Baseline{Schema: 1, Entries: []Entry{{ID: "pkg.F", File: "p/a.go", CRAP: 20.55}}}
	result := score.Result{
		Summary: score.Summary{Functions: 1, Violations: 1},
		Entries: []score.Entry{{ID: "pkg.F", File: "p/a.go", Line: 30, CRAP: 20.55, Violation: true}},
	}
	got := Apply(result, base)
	if !got.Entries[0].Baselined || got.Summary.Violations != 0 {
		t.Fatalf("line shift baseline apply = %+v", got)
	}
}

func TestBaselineLoadRejectsInvalidDocuments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data string
	}{
		{name: "schema", data: `{"schema":2,"entries":[]}`},
		{name: "malformed", data: `{"schema":`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(fstest.MapFS{"baseline.json": &fstest.MapFile{Data: []byte(tt.data)}}, "baseline.json")
			if err == nil {
				t.Fatal("Load() error = nil")
			}
		})
	}

	_, err := Load(fstest.MapFS{}, "missing.json")
	if err == nil {
		t.Fatal("Load(missing) error = nil")
	}
}

func TestBaselineApplySuppressesWarningViolation(t *testing.T) {
	t.Parallel()
	base := Baseline{Schema: 1, Entries: []Entry{{ID: "pkg.Warn", CRAP: 20}}}
	result := score.Result{
		Summary: score.Summary{Functions: 1, Warnings: 1},
		Entries: []score.Entry{{
			ID: "pkg.Warn", CRAP: 19, Violation: true, Severity: score.SeverityWarning,
		}},
	}
	got := Apply(result, base)
	if !got.Entries[0].Baselined {
		t.Fatal("warning violation was not marked baselined")
	}
	if got.Summary.Warnings != 0 || got.Summary.BaselinedViolations != 1 {
		t.Fatalf("warning summary=%+v", got.Summary)
	}
}

func TestBaselineWriteRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	link := filepath.Join(dir, "baseline.json")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := Write(link, score.Result{}); err == nil {
		t.Fatal("Write(symlink) error = nil")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep" {
		t.Fatalf("symlink target changed: %q", got)
	}
}
