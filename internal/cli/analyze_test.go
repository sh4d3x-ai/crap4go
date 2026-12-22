package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStaleProfileWarning(t *testing.T) {
	dir := writeCLITestProject(t)
	source := filepath.Join(dir, "p", "a.go")
	profile := filepath.Join(dir, "coverage.out")

	profileTime := time.Unix(1_700_000_000, 0)
	sourceTime := profileTime.Add(time.Hour)
	if err := os.Chtimes(source, sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(profile, profileTime, profileTime); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("stale profile code = %d, stderr=%s", code, errOut.String())
	}
	want := "warning: coverage profile coverage.out is older than analyzed source (p/a.go); re-run tests to refresh"
	if got := strings.Count(errOut.String(), "warning: coverage profile"); got != 1 {
		t.Fatalf("warning count = %d, stderr=%q", got, errOut.String())
	}
	if !strings.Contains(errOut.String(), want) {
		t.Fatalf("stderr = %q, want %q", errOut.String(), want)
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}

	if err := os.Chtimes(source, profileTime, profileTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(profile, sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = Run([]string{"analyze", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("fresh profile code = %d, stderr=%s", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "older than analyzed source") {
		t.Fatalf("fresh profile unexpectedly warned: %q", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	runner := &fakeTestRunner{}
	code = RunWithRunner([]string{"analyze", "--run-tests", "--format", "json"}, &out, &errOut, nil, runner)
	if code != 0 {
		t.Fatalf("run-tests code = %d, stderr=%s", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "older than analyzed source") {
		t.Fatalf("--run-tests unexpectedly warned: %q", errOut.String())
	}
}

func TestStaleProfileWarningIsDeterministicAndPreservesOutput(t *testing.T) {
	dir := writeCLITestProject(t)
	profile := filepath.Join(dir, "coverage.out")
	secondSource := filepath.Join(dir, "p", "b.go")
	if err := os.WriteFile(secondSource, []byte("package p\n\nfunc B() int { return 2 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	profileTime := time.Unix(1_700_000_000, 0)
	sourceTime := profileTime.Add(time.Hour)
	for _, source := range []string{filepath.Join(dir, "p", "a.go"), secondSource} {
		if err := os.Chtimes(source, sourceTime, sourceTime); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(profile, profileTime, profileTime); err != nil {
		t.Fatal(err)
	}

	var staleOut, staleErr bytes.Buffer
	staleCode := Run([]string{"analyze", "--format", "json"}, &staleOut, &staleErr)
	wantWarning := "warning: coverage profile coverage.out is older than analyzed source (p/a.go); re-run tests to refresh"
	if staleCode != 0 || !strings.Contains(staleErr.String(), wantWarning) {
		t.Fatalf("stale run code = %d, stderr = %q, want code 0 and %q", staleCode, staleErr.String(), wantWarning)
	}
	if got := strings.Count(staleErr.String(), "warning: coverage profile"); got != 1 {
		t.Fatalf("stale warning count = %d, stderr = %q", got, staleErr.String())
	}

	for _, source := range []string{filepath.Join(dir, "p", "a.go"), secondSource} {
		if err := os.Chtimes(source, profileTime, profileTime); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(profile, sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	var freshOut, freshErr bytes.Buffer
	freshCode := Run([]string{"analyze", "--format", "json"}, &freshOut, &freshErr)
	if freshCode != staleCode {
		t.Fatalf("exit code changed: stale = %d, fresh = %d", staleCode, freshCode)
	}
	if !bytes.Equal(freshOut.Bytes(), staleOut.Bytes()) {
		t.Fatalf("stdout changed with stale profile:\n stale: %s\n fresh: %s", staleOut.Bytes(), freshOut.Bytes())
	}
	if freshErr.Len() != 0 {
		t.Fatalf("fresh profile stderr = %q, want empty", freshErr.String())
	}
}

func TestStaleProfileWarningDoesNotPrintAbsoluteProfile(t *testing.T) {
	dir := writeCLITestProject(t)
	source := filepath.Join(dir, "p", "a.go")
	profile := filepath.Join(dir, "coverage.out")
	profileTime := time.Unix(1_700_000_000, 0)
	sourceTime := profileTime.Add(time.Hour)
	if err := os.Chtimes(source, sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(profile, profileTime, profileTime); err != nil {
		t.Fatal(err)
	}

	for _, profileArg := range []string{"coverage.out", profile} {
		t.Run(profileArg, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run([]string{"analyze", "--format", "json", "--coverprofile", profileArg}, &out, &errOut)
			if code != 0 {
				t.Fatalf("stale profile code = %d, stderr=%s", code, errOut.String())
			}
			if strings.Contains(errOut.String(), dir+string(filepath.Separator)) {
				t.Fatalf("stderr contains absolute path: %q", errOut.String())
			}
			if !strings.Contains(errOut.String(), "coverage profile coverage.out is older") {
				t.Fatalf("stderr = %q, want relative profile name", errOut.String())
			}
		})
	}
}

func TestProfileWarningPathFallsBackToBaseOnRelError(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "module")
	profilePath := filepath.Join(string(filepath.Separator), "coverage-volume", "cov.out")
	got := profileWarningPath(root, profilePath, func(string, string) (string, error) {
		return "", &os.PathError{Op: "Rel", Path: profilePath, Err: os.ErrInvalid}
	})
	if want := filepath.Base(profilePath); got != want {
		t.Fatalf("profileWarningPath() = %q, want base name %q", got, want)
	}
	if filepath.IsAbs(got) {
		t.Fatalf("profileWarningPath() returned absolute path %q", got)
	}
}

func TestSameLineFunctionsEndToEnd(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":        "module example.com/same_line\n\ngo 1.27\n",
		"basic.go":      "package same_line\n\nfunc A() int { return 1 }; func B() int { return 2 }\n",
		"basic_test.go": "package same_line\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 { t.Fatal(\"A returned wrong value\") }\n}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "-coverprofile=coverage.out", "./...")
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test -coverprofile: %v: %s", err, output)
	}
	sourceTime := time.Unix(1_700_000_000, 0)
	profileTime := sourceTime.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "basic.go"), sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "coverage.out"), profileTime, profileTime); err != nil {
		t.Fatal(err)
	}

	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "json", "--coverprofile", "coverage.out"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("check code = %d, stderr=%s", code, errOut.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errOut.String())
	}

	var document struct {
		Entries []struct {
			ID       string  `json:"id"`
			Coverage float64 `json:"coverage"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
	coverages := make(map[string]float64)
	for _, entry := range document.Entries {
		coverages[entry.ID] = entry.Coverage
	}
	if got := coverages["example.com/same_line.A"]; got != 1 {
		t.Errorf("A coverage = %v, want 1", got)
	}
	if got := coverages["example.com/same_line.B"]; got != 0 {
		t.Errorf("B coverage = %v, want 0", got)
	}
}

func TestNoMatchingSourcesExitTwo(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["./typo/..."]
coverage:
  profile: coverage.out
  required: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("Run(analyze) code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if !bytes.Contains(errOut.Bytes(), []byte("no analyzable Go files matched source patterns")) {
		t.Fatalf("stderr = %q, want no matching files message", errOut.String())
	}
}

func TestTrailingSlashAndBackslashPatternsExitZero(t *testing.T) {
	for _, pattern := range []string{"./p/", `.\p`} {
		t.Run(pattern, func(t *testing.T) {
			writeCLITestProject(t)
			var out, errOut bytes.Buffer
			code := Run([]string{"analyze", "--format", "json", pattern}, &out, &errOut)
			if code != 0 {
				t.Fatalf("Run(analyze %q) code = %d, stderr=%s", pattern, code, errOut.String())
			}
		})
	}
}

func TestDotPatternsSelectWholeModule(t *testing.T) {
	writeCLITestProject(t)
	for _, args := range [][]string{
		{"analyze", "."},
		{"analyze", "./"},
		{"analyze", `.\`},
		{"check", "."},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run(args, &out, &errOut)
			if code != 0 {
				t.Fatalf("Run(%v) code = %d, stderr=%s", args, code, errOut.String())
			}
		})
	}
}

func TestConfigSourcesDotSelectsWholeModule(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["."]
coverage:
  profile: coverage.out
  required: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("Run(analyze) code = %d, stderr=%s", code, errOut.String())
	}
}

func TestMalformedGlobExitTwo(t *testing.T) {
	writeCLITestProject(t)
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "["}, &out, &errOut)
	if code != 2 {
		t.Fatalf("malformed glob code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if !bytes.Contains(errOut.Bytes(), []byte("malformed pattern")) {
		t.Fatalf("stderr = %q, want malformed pattern diagnostic", errOut.String())
	}
}

func TestNestedModuleSelectionExitTwoNamesSelection(t *testing.T) {
	writeCLITestProject(t)
	if err := os.Mkdir("sub", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("sub/go.mod", []byte("module example.com/sub\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("sub/a.go", []byte("package sub\nfunc F() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "./sub"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("nested module code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if !bytes.Contains(errOut.Bytes(), []byte("./sub")) ||
		!bytes.Contains(errOut.Bytes(), []byte("nested go.mod")) {
		t.Fatalf("stderr = %q, want selection and nested go.mod reason", errOut.String())
	}
}

func TestAnalyzeExplicitAndDefault(t *testing.T) {
	writeCLITestProject(t)
	for _, args := range [][]string{{"analyze", "--format", "json"}, {"--format", "json"}} {
		var out, errOut bytes.Buffer
		code := Run(args, &out, &errOut)
		if code != 0 {
			t.Fatalf("Run(%v) code = %d, stderr=%s", args, code, errOut.String())
		}
		var document map[string]any
		if err := json.Unmarshal(out.Bytes(), &document); err != nil {
			t.Fatalf("Run(%v) stdout is not JSON: %v: %q", args, err, out.String())
		}
	}
}

func TestAnalysisErrorsExitThree(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.Remove(filepath.Join(dir, "coverage.out")); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "json"}, &out, &errOut)
	if code != 3 {
		t.Fatalf("missing profile code = %d, want 3; stderr=%s", code, errOut.String())
	}
	if err := os.WriteFile("coverage.out", []byte("malformed profile\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = Run([]string{"analyze", "--format", "json"}, &out, &errOut)
	if code != 3 {
		t.Fatalf("malformed profile code = %d, want 3; stderr=%s", code, errOut.String())
	}
	if out.Len() != 0 {
		t.Fatalf("malformed JSON run wrote stdout: %q", out.String())
	}
	if errOut.Len() == 0 {
		t.Fatal("malformed JSON run did not write diagnostics to stderr")
	}
}

func TestMalformedGoSourceExitThree(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte("package p\nfunc F(\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "json"}, &out, &errOut)
	if code != 3 {
		t.Fatalf("malformed source code = %d, want 3; stderr=%s", code, errOut.String())
	}
}

func TestJSONStdoutAndDiagnosticsSeparation(t *testing.T) {
	writeCLITestProject(t)
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, stderr=%s", code, errOut.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", errOut.String())
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not a JSON document: %v: %q", err, out.String())
	}
}

func TestMissingSkipExitZeroAndListsUncoveredUnknown(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte(`package p
func F() {
	if true {}
	if true {}
	if true {}
	if true {}
	if true {}
	if true {}
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	sourceTime := time.Unix(1_700_000_000, 0)
	profileTime := sourceTime.Add(time.Hour)
	if err := os.Chtimes("p/a.go", sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes("coverage.out", profileTime, profileTime); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["."]
crap:
  threshold: 30
coverage:
  profile: coverage.out
  required: true
  missing: skip
`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, format := range []string{"json", "console"} {
		t.Run(format, func(t *testing.T) {
			assertMissingSkipFormat(t, format)
		})
	}

	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["."]
crap:
  threshold: 30
coverage:
  profile: coverage.out
  required: true
  missing: zero
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("Run(check zero) code = %d, want 1; stderr=%s", code, errOut.String())
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("zero-mode stdout is not JSON: %v: %q", err, out.String())
	}
	summary := document["summary"].(map[string]any)
	if summary["functions"] != float64(1) || summary["violations"] != float64(1) {
		t.Errorf("zero-mode summary = %v, want functions=1 violations=1", summary)
	}
}

func assertMissingSkipFormat(t *testing.T, format string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", format}, &out, &errOut)
	if code != 0 {
		t.Fatalf("Run(analyze --format %s) code = %d, stderr=%s", format, code, errOut.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr = %q, want empty for %s", errOut.String(), format)
	}
	if format == "json" {
		var document map[string]any
		if err := json.Unmarshal(out.Bytes(), &document); err != nil {
			t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
		}
		summary := document["summary"].(map[string]any)
		if summary["violations"] != float64(0) {
			t.Errorf("violations = %v, want 0", summary["violations"])
		}
		unknown := document["uncovered_unknown"].([]any)
		if got := unknown[0].(map[string]any)["id"]; got != "example.com/test/p.F" {
			t.Errorf("uncovered_unknown[0].id = %v, want example.com/test/p.F", got)
		}
		return
	}
	if !strings.Contains(out.String(), "uncovered-unknown: example.com/test/p.F · p/a.go:2") {
		t.Errorf("console stdout missing uncovered_unknown:\n%s", out.String())
	}
}
