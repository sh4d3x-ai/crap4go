package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
