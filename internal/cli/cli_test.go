package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunVersionAndInit(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	var out, errOut bytes.Buffer
	if code := Run([]string{"--version"}, &out, &errOut); code != 0 {
		t.Fatalf("version code = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "crap4go") {
		t.Fatalf("version output = %q", out.String())
	}
	out.Reset()
	if code := Run([]string{"init"}, &out, &errOut); code != 0 {
		t.Fatalf("init code = %d, stderr=%s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "crap4go.yaml")); err != nil {
		t.Fatalf("init config missing: %v", err)
	}
}

func TestRunUnknownConfigAndFormat(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.WriteFile("go.mod", []byte("module example.com/test\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("unknown: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"check"}, &out, &errOut); code != 2 {
		t.Fatalf("code = %d, want 2; stderr=%s", code, errOut.String())
	}
}

func TestRunWithVersionBothForms(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--version"}, {"version"}} {
		var out, errOut bytes.Buffer
		if code := RunWithVersion(args, "v1.2.3", &out, &errOut); code != 0 {
			t.Fatalf("RunWithVersion(%v) code = %d", args, code)
		}
		if out.String() != "crap4go v1.2.3\n" {
			t.Fatalf("RunWithVersion(%v) output = %q", args, out.String())
		}
	}
}

func TestDeprecatedTopLevelThresholdWarningAndPrecedence(t *testing.T) {
	writeCLITestProject(t)

	tests := []struct {
		name     string
		config   string
		want     float64
		wantWarn bool
	}{
		{name: "deprecated top-level", config: "threshold: 25\ncoverage:\n  profile: coverage.out\n", want: 25, wantWarn: true},
		{name: "canonical takes precedence", config: "threshold: 25\ncrap:\n  threshold: 40\ncoverage:\n  profile: coverage.out\n", want: 40, wantWarn: true},
		{name: "canonical only", config: "crap:\n  threshold: 40\ncoverage:\n  profile: coverage.out\n", want: 40, wantWarn: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile("crap4go.yaml", []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			code := Run([]string{"check", "--format", "json"}, &out, &errOut)
			if code != 0 {
				t.Fatalf("code = %d, stderr=%s", code, errOut.String())
			}
			var report struct {
				Threshold float64 `json:"threshold"`
			}
			if err := json.Unmarshal(out.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if report.Threshold != tt.want {
				t.Fatalf("threshold = %v, want %v", report.Threshold, tt.want)
			}
			if got := strings.Contains(errOut.String(), "warning: config key \"threshold\" is deprecated; use \"crap.threshold\""); got != tt.wantWarn {
				t.Fatalf("deprecation warning = %v, want %v; stderr=%q", got, tt.wantWarn, errOut.String())
			}
		})
	}
}

func TestRunThresholdSpecialAndCoverprofilePaths(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.WriteFile("go.mod", []byte("module example.com/test\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("p", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("p", "a.go"), []byte("package p\nfunc F() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("coverage.out", []byte("mode: set\nexample.com/test/p/a.go:2.12,2.13 1 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, threshold := range []string{"NaN", "+Inf", "-Inf"} {
		var out, errOut bytes.Buffer
		code := Run([]string{"check", "--threshold", threshold, "--coverprofile", "./coverage.out"}, &out, &errOut)
		if code != 2 {
			t.Errorf("threshold %s code = %d, want 2; stderr=%s", threshold, code, errOut.String())
		}
	}

	for _, profile := range []string{"./coverage.out", filepath.Join(dir, "coverage.out")} {
		var out, errOut bytes.Buffer
		code := Run([]string{"check", "--threshold", "0", "--coverprofile", profile}, &out, &errOut)
		if code != 1 {
			t.Errorf("profile %s code = %d, want 1; stderr=%s", profile, code, errOut.String())
		}
	}
}

func TestRunCheckCrapDisabled(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.WriteFile("go.mod", []byte("module example.com/test\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("p", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("p/a.go", []byte("package p\nfunc F() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("coverage.out", []byte("mode: set\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("crap4go.yaml", []byte("crap:\n  enabled: false\n  threshold: 0\ncoverage:\n  profile: coverage.out\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"check"}, &out, &errOut); code != 0 {
		t.Fatalf("disabled code = %d, stderr=%s", code, errOut.String())
	}
}
