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

func TestRunAnalyzeFormatGitHub(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte("package p\n\nfunc F() int {\n\tif true { return 1 }\n\treturn 0\n}\n"), 0o600); err != nil {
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

	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "github", "--threshold", "0"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("violation code = %d, want 1; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "::error file=p/a.go,line=3,title=CRAP violation::") {
		t.Errorf("GitHub stdout missing violation annotation:\n%s", out.String())
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = Run([]string{"analyze", "--format", "github", "--threshold", "100"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("clean code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if out.Len() != 0 {
		t.Errorf("clean GitHub stdout = %q, want empty", out.String())
	}
}

func TestRunAnalyzeInvalidFormatExits2(t *testing.T) {
	writeCLITestProject(t)
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "xml"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("invalid format code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "must be console, json, or github") {
		t.Errorf("stderr = %q, want github-aware invalid format diagnostic", errOut.String())
	}
}

func writeMinTotalCoverageProfile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("coverage.out", []byte("mode: set\nexample.com/test/p/a.go:2.1,2.10 8 1\nexample.com/test/p/a.go:3.1,3.10 2 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeMinTotalConfig(t *testing.T, minimum string) {
	t.Helper()
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\ncoverage:\n  profile: coverage.out\n  required: true\n  min_total: "+minimum+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeMinChangedProject(t *testing.T, minimum string, profile string) {
	t.Helper()
	writeCLITestProject(t)
	if err := os.WriteFile("coverage.out", []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte(
		"version: 1\ncoverage:\n  profile: coverage.out\n  required: true\n  min_changed: "+minimum+"\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}
}

func changedLineGitRunner() *fakeGitRunner {
	return &fakeGitRunner{diffOut: []byte(
		"diff --git a/p/a.go b/p/a.go\n--- a/p/a.go\n+++ b/p/a.go\n@@ -1,3 +2,3 @@\n+func F() {}\n",
	)}
}

func TestRunCheckDiffMinChangedPass(t *testing.T) {
	writeMinChangedProject(t, "50", "mode: set\nexample.com/test/p/a.go:2.1,2.10 8 1\nexample.com/test/p/a.go:3.1,3.10 2 0\n")
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"check", "--diff", "--format", "console"}, &out, &errOut, changedLineGitRunner(), &fakeTestRunner{})
	if code != 0 {
		t.Fatalf("check code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "changed-line coverage: 80.00% (minimum 50.00%)") {
		t.Fatalf("stdout missing changed-line coverage:\n%s", out.String())
	}
}

func TestRunCheckDiffMinChangedFail(t *testing.T) {
	writeMinChangedProject(t, "90", "mode: set\nexample.com/test/p/a.go:2.1,2.10 5 1\nexample.com/test/p/a.go:3.1,3.10 5 0\n")
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"check", "--diff", "--format", "console"}, &out, &errOut, changedLineGitRunner(), &fakeTestRunner{})
	if code != 1 {
		t.Fatalf("check code = %d, want 1; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "changed-line coverage 50.00% is below minimum 90.00%") {
		t.Fatalf("stderr = %q, want changed-line minimum diagnostic", errOut.String())
	}
}

func TestRunCheckDiffEmptyStatementsPasses(t *testing.T) {
	writeMinChangedProject(t, "90", "mode: set\n")
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"check", "--diff", "--format", "console"}, &out, &errOut, changedLineGitRunner(), &fakeTestRunner{})
	if code != 0 {
		t.Fatalf("check code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "changed-line coverage: 100.00%") {
		t.Fatalf("stdout missing 100%% changed-line coverage:\n%s", out.String())
	}
}

func TestRunCheckMinChangedWithoutDiffIsNoop(t *testing.T) {
	writeMinChangedProject(t, "90", "mode: set\nexample.com/test/p/a.go:2.1,2.10 5 0\n")
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "console"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("check code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "changed-line coverage:") || strings.Contains(errOut.String(), "changed-line coverage") {
		t.Fatalf("without diff unexpectedly applied min_changed: stdout=%q stderr=%q", out.String(), errOut.String())
	}
}

func TestRunCheckUnsetMinChangedLeavesOutputUnchanged(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(
		"version: 1\ncoverage:\n  profile: coverage.out\n  required: true\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "console"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("check code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "changed-line coverage:") ||
		strings.Contains(out.String(), "minimum") ||
		strings.Contains(errOut.String(), "changed-line coverage") {
		t.Fatalf("unset min_changed changed output: stdout=%q stderr=%q", out.String(), errOut.String())
	}
}

func TestRunCheckMinTotalPass(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalCoverageProfile(t)
	writeMinTotalConfig(t, "50")

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "console"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("check code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "total coverage: 80.00% (minimum 50.00%)") {
		t.Fatalf("stdout missing total coverage line:\n%s", out.String())
	}
}

func TestRunCheckMinTotalFail(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalCoverageProfile(t)
	writeMinTotalConfig(t, "90")

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "console"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("check code = %d, want 1; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "total coverage 80.00% is below minimum 90.00%") {
		t.Fatalf("stderr = %q, want minimum coverage diagnostic", errOut.String())
	}
}

func TestRunCheckWriteBaselineStillAppliesMinTotal(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalCoverageProfile(t)
	writeMinTotalConfig(t, "90")

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--write-baseline", "--baseline", "baseline.json", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr=%s", code, errOut.String())
	}
	if _, err := os.Stat("baseline.json"); err != nil {
		t.Fatalf("baseline must be written before min_total gate: %v", err)
	}
	if !strings.Contains(errOut.String(), "total coverage 80.00% is below minimum 90.00%") {
		t.Fatalf("stderr = %q, want minimum coverage diagnostic", errOut.String())
	}
}

func TestRunCheckInvalidMinTotalExits2(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalCoverageProfile(t)
	writeMinTotalConfig(t, "150")

	var out, errOut bytes.Buffer
	code := Run([]string{"check"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("check code = %d, want 2; stderr=%s", code, errOut.String())
	}
}

func TestRunCheckMinTotalMissingRequiredProfileExits3(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalConfig(t, "90")
	if err := os.Remove("coverage.out"); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check"}, &out, &errOut)
	if code != 3 {
		t.Fatalf("check code = %d, want 3; stderr=%s", code, errOut.String())
	}
}

func TestRunCheckDiffMinChangedMissingRequiredProfileExits3(t *testing.T) {
	writeMinChangedProject(t, "90", "mode: set\n")
	if err := os.Remove("coverage.out"); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := RunWithRunner(
		[]string{"check", "--diff", "--format", "console"},
		&out,
		&errOut,
		changedLineGitRunner(),
		&fakeTestRunner{},
	)
	if code != 3 {
		t.Fatalf("check code = %d, want 3; stderr=%s", code, errOut.String())
	}
}

func TestRunAnalyzeIgnoresMinTotal(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalCoverageProfile(t)
	writeMinTotalConfig(t, "90")

	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "console"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("analyze code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "total coverage:") || strings.Contains(errOut.String(), "below minimum") {
		t.Fatalf("analyze unexpectedly applied min_total: stdout=%q stderr=%q", out.String(), errOut.String())
	}
}

func TestRunCheckTestAssertionsWarningExits0(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.WriteFile(filepath.Join(dir, "p", "weak_test.go"), []byte("package p\nimport \"testing\"\nfunc TestWeak(t *testing.T) { F() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\nsources: [\"./...\"]\nexclude: [\"**/*_test.go\"]\ntests:\n  no_assertions:\n    enabled: true\n    severity: warning\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
	}
	want := "warning: test TestWeak has no assertion (p/weak_test.go:"
	if !strings.Contains(errOut.String(), want) {
		t.Fatalf("stderr = %q, want %q", errOut.String(), want)
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
}

func TestRunCheckTestAssertionsParseErrorExits3(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.WriteFile(filepath.Join(dir, "p", "broken_test.go"), []byte("package p\nfunc TestBroken(t *testing.T {\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\nsources: [\"./...\"]\nexclude: [\"**/*_test.go\"]\ntests:\n  no_assertions:\n    enabled: true\n    severity: warning\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check"}, &out, &errOut)
	if code != 3 {
		t.Fatalf("code = %d, want 3; stderr=%s", code, errOut.String())
	}
}

func TestRunCheckTestAssertionsHonorsTopLevelExclude(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.WriteFile(filepath.Join(dir, "p", "excluded_test.go"), []byte("package p\nimport \"testing\"\nfunc TestExcluded(t *testing.T) { F() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\nsources: [\"./...\"]\nexclude: [\"p/excluded_test.go\"]\ntests:\n  no_assertions:\n    enabled: true\n    severity: error\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "TestExcluded") {
		t.Fatalf("top-level exclude was ignored: %q", errOut.String())
	}
}

func TestRunCheckTestAssertionsHonorsExplicitExclude(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.WriteFile(filepath.Join(dir, "p", "weak_test.go"), []byte("package p\nimport \"testing\"\nfunc TestWeak(t *testing.T) { F() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\nsources: [\"./...\"]\ntests:\n  no_assertions:\n    enabled: true\n    severity: error\n    exclude: [\"**/*_test.go\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "has no assertion") {
		t.Fatalf("explicit exclude was ignored: %q", errOut.String())
	}
}

func TestRunCheckTestAssertionsErrorExits1(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.WriteFile(filepath.Join(dir, "p", "weak_test.go"), []byte("package p\nimport \"testing\"\nfunc TestWeak(t *testing.T) { F() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\nsources: [\"./...\"]\nexclude: [\"**/*_test.go\"]\ntests:\n  no_assertions:\n    enabled: true\n    severity: error\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "error: test TestWeak has no assertion") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunAnalyzeSkipsTestAssertions(t *testing.T) {
	dir := writeCLITestProject(t)
	if err := os.WriteFile(filepath.Join(dir, "p", "weak_test.go"), []byte("package p\nimport \"testing\"\nfunc TestWeak(t *testing.T) { F() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\nsources: [\"./...\"]\nexclude: [\"**/*_test.go\"]\ntests:\n  no_assertions:\n    enabled: true\n    severity: error\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"analyze"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "has no assertion") {
		t.Fatalf("analyze unexpectedly ran test gate: %q", errOut.String())
	}
}

func TestRunCheckWithoutMinTotalUnchanged(t *testing.T) {
	writeCLITestProject(t)
	writeMinTotalCoverageProfile(t)
	if err := os.WriteFile("crap4go.yaml", []byte("version: 1\ncoverage:\n  profile: coverage.out\n  required: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("check code = %d, want 0; stderr=%s", code, errOut.String())
	}
	var document struct {
		Summary map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if _, ok := document.Summary["total_coverage"]; ok {
		t.Error("JSON unexpectedly contains total_coverage")
	}
	if _, ok := document.Summary["min_total_coverage"]; ok {
		t.Error("JSON unexpectedly contains min_total_coverage")
	}
}

func TestRunAnalyzeFirstMatchingOverrideWins(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(`crap:
  threshold: 0
  severity: error
  overrides:
    - path: "p/**"
      threshold: 100
      severity: warning
    - path: "p/a.go"
      threshold: 0
      severity: error
coverage:
  profile: coverage.out
  required: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("Run() code = %d, want 0 (first override warning), stderr=%s", code, errOut.String())
	}
	var document struct {
		Entries []struct {
			Threshold float64 `json:"threshold"`
			Severity  string  `json:"severity"`
		} `json:"entries"`
		Summary struct {
			Violations int `json:"violations"`
			Warnings   int `json:"warnings"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(document.Entries))
	}
	if document.Entries[0].Threshold != 100 || document.Entries[0].Severity != "warning" {
		t.Errorf("entry override = threshold %v severity %q, want 100/warning", document.Entries[0].Threshold, document.Entries[0].Severity)
	}
	if document.Summary.Violations != 0 || document.Summary.Warnings != 0 {
		t.Errorf("summary violations/warnings = %d/%d, want 0/0", document.Summary.Violations, document.Summary.Warnings)
	}
}

type thresholdFallbackEntry struct {
	File      string   `json:"file"`
	Threshold *float64 `json:"threshold"`
	Severity  string   `json:"severity"`
	Violation bool     `json:"violation"`
}

func assertThresholdFallbackEntries(t *testing.T, entries []thresholdFallbackEntry) {
	t.Helper()
	byFile := make(map[string]thresholdFallbackEntry, len(entries))
	for _, entry := range entries {
		byFile[entry.File] = entry
	}
	matched, ok := byFile["p/a.go"]
	if !ok {
		t.Fatal("missing matched p/a.go entry")
	}
	if matched.Threshold == nil || *matched.Threshold != 100 || matched.Severity != "warning" || matched.Violation {
		t.Errorf("matched override entry = %+v, want threshold 100/warning/non-violating", matched)
	}
	unmatched, ok := byFile["p/b.go"]
	if !ok {
		t.Fatal("missing non-matching p/b.go entry")
	}
	if !unmatched.Violation {
		t.Error("non-matching entry violation = false, want true using fallback 0")
	}
	if unmatched.Threshold != nil {
		t.Errorf("non-matching entry threshold = %v, want omitted fallback", *unmatched.Threshold)
	}
}

func TestRunAnalyzeThresholdOverrideFallbackOnly(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/b.go", []byte("package p\n\nfunc G() int { return 2 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte(`crap:
  threshold: 30
  severity: error
  overrides:
    - path: "p/a.go"
      threshold: 100
      severity: warning
coverage:
  profile: coverage.out
  required: false
`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--threshold", "0", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1 (non-matching fallback is an error violation), stderr=%s", code, errOut.String())
	}
	var document struct {
		Threshold float64                  `json:"threshold"`
		Entries   []thresholdFallbackEntry `json:"entries"`
	}
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Threshold != 0 {
		t.Errorf("fallback threshold = %v, want 0", document.Threshold)
	}
	assertThresholdFallbackEntries(t, document.Entries)
}

func TestRunAnalyzeWarningViolationExits0(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte("package p\n\nfunc F() int {\n\tif true { return 1 }\n\treturn 0\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte(`crap:
  threshold: 0
  severity: warning
coverage:
  profile: coverage.out
  required: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--format", "console"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("Run() code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "[warn]") {
		t.Errorf("console missing [warn] marker:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "warnings") {
		t.Errorf("console missing warnings summary:\n%s", out.String())
	}
}

func TestRunAnalyzeErrorViolationExits1(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte("package p\n\nfunc F() int {\n\tif true { return 1 }\n\treturn 0\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte(`crap:
  threshold: 0
  severity: error
coverage:
  profile: coverage.out
  required: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1; stderr=%s", code, errOut.String())
	}
}

func TestRunAnalyzeWriteBaselineAndCheck(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte("package p\n\nfunc F() int {\n\tif true { return 1 }\n\treturn 0\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("crap:\n  threshold: 0\ncoverage:\n  profile: coverage.out\n  required: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--write-baseline", "--baseline", "baseline.json", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("write baseline code = %d, stderr=%s", code, errOut.String())
	}
	data, err := os.ReadFile("baseline.json")
	if err != nil {
		t.Fatalf("baseline file: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("baseline file is empty")
	}

	out.Reset()
	errOut.Reset()
	code = Run([]string{"check", "--baseline", "baseline.json", "--format", "json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("unchanged check code = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"baselined": true`) {
		t.Fatalf("unchanged check missing baselined marker: %s", out.String())
	}

	if err := os.WriteFile("p/a.go", []byte("package p\n\nfunc F() int {\n\tif true { if true { return 1 } }\n\treturn 0\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = Run([]string{"check", "--baseline", "baseline.json", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("worsened check code = %d, want 1, stderr=%s", code, errOut.String())
	}
}

func TestRunAnalyzeMissingExplicitBaselineExits2(t *testing.T) {
	writeCLITestProject(t)
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--baseline", "missing.json"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, want 2, stderr=%s", code, errOut.String())
	}
}

func TestRunAnalyzeWriteBaselineRefusesSymlink(t *testing.T) {
	writeCLITestProject(t)
	target := "target.json"
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, "baseline.json"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--write-baseline", "--baseline", "baseline.json"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, want 2, stderr=%s", code, errOut.String())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("symlink target changed: %q", data)
	}
}
