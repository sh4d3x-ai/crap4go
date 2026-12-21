package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/sh4d3x-ai/crap4go/internal/complexity"
	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
)

type fakeGitRunner struct {
	dirArgs  []string
	diffArgs []string
	diffErr  error
	diffOut  []byte
}

func (f *fakeGitRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if len(args) >= 1 && args[0] == "rev-parse" {
		if len(args) >= 2 && args[1] == "--show-toplevel" {
			return []byte(".\n"), f.diffErr
		}
		return []byte("\n"), f.diffErr
	}
	if len(args) > 0 && args[0] == "-c" {
		f.diffArgs = append([]string(nil), args...)
		if f.diffErr != nil {
			return nil, f.diffErr
		}
		return f.diffOut, nil
	}
	f.dirArgs = append([]string(nil), args...)
	return nil, f.diffErr
}

type fakeTestRunner struct {
	called bool
	args   []string
	err    error
}

func (f *fakeTestRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	f.called = true
	f.args = append([]string(nil), args...)
	if f.err != nil {
		return nil, f.err
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-coverprofile=") {
			return nil, os.WriteFile(strings.TrimPrefix(arg, "-coverprofile="), []byte("mode: set\n"), 0o600)
		}
	}
	return nil, errors.New("missing -coverprofile argument")
}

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

func TestScopeUnitsChangedAndDiff(t *testing.T) {
	t.Parallel()
	units := []complexity.Unit{
		{ID: "a", File: "p/a.go", Line: 10, EndLine: 12},
		{ID: "b", File: "p/b.go", Line: 20, EndLine: 22},
	}
	changed := scopeUnits(units, true, map[string]struct{}{"p/a.go": {}}, false, nil)
	if len(changed) != 1 || changed[0].ID != "a" {
		t.Fatalf("changed scope = %#v", changed)
	}
	diff := scopeUnits(units, false, nil, true, map[string][]gitscope.LineRange{
		"p/b.go": {{Start: 21, End: 21}},
	})
	if len(diff) != 1 || diff[0].ID != "b" {
		t.Fatalf("diff scope = %#v", diff)
	}

	if changed := scopeUnits(units, true, map[string]struct{}{}, false, nil); len(changed) != 0 {
		t.Fatalf("empty changed scope = %#v, want no units", changed)
	}
	if diff := scopeUnits(units, false, nil, true, map[string][]gitscope.LineRange{}); len(diff) != 0 {
		t.Fatalf("empty diff scope = %#v, want no units", diff)
	}
}

func TestRunChangedAndDiffEmptyGitOutput(t *testing.T) {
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
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	for _, scopeFlag := range []string{"--changed", "--diff"} {
		t.Run(scopeFlag, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run([]string{"check", scopeFlag, "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut)
			if code != 0 {
				t.Fatalf("code = %d, stderr=%s", code, errOut.String())
			}
			if !strings.Contains(out.String(), `"functions": 0`) {
				t.Fatalf("output = %q, want functions: 0", out.String())
			}
		})
	}
}

func TestInitRefusesOverwriteAndForceOverwrites(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	const custom = "threshold: 99\n"
	if err := os.WriteFile("crap4go.yaml", []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, &out, &errOut); code != 2 {
		t.Fatalf("init code = %d, want 2; stderr=%s", code, errOut.String())
	}
	data, err := os.ReadFile("crap4go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != custom {
		t.Fatalf("init without force changed config: %q", data)
	}

	out.Reset()
	errOut.Reset()
	if code := Run([]string{"init", "--force"}, &out, &errOut); code != 0 {
		t.Fatalf("init --force code = %d, stderr=%s", code, errOut.String())
	}
	data, err = os.ReadFile("crap4go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == custom || !strings.Contains(string(data), "threshold: 30") {
		t.Fatalf("init --force did not overwrite config: %q", data)
	}
}

func TestOutsideGitScopeExitTwo(t *testing.T) {
	dir := writeCLITestProject(t)
	for _, flag := range []string{"--changed", "--diff"} {
		t.Run(flag, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run([]string{"check", flag, "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut)
			if code != 2 {
				t.Fatalf("code = %d, want 2; dir=%s; stderr=%s", code, dir, errOut.String())
			}
		})
	}
}

func TestDiffBaseForwardedToGit(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("p/a.go", []byte("package p\nfunc F() {}\n\nfunc G() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRunner := &fakeGitRunner{diffOut: []byte("diff --git a/p/a.go b/p/a.go\n--- a/p/a.go\n+++ b/p/a.go\n@@ -1,3 +1,3 @@\n+...\n")}
	testRunner := &fakeTestRunner{}
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"analyze", "--diff-base", "main", "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut, gitRunner, testRunner)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if len(gitRunner.diffArgs) < 2 {
		t.Fatalf("diff args too short: %v", gitRunner.diffArgs)
	}
	if gitRunner.diffArgs[len(gitRunner.diffArgs)-2] != "main" || gitRunner.diffArgs[len(gitRunner.diffArgs)-1] != "--" {
		t.Fatalf("diff args do not end with main before --: %v", gitRunner.diffArgs)
	}
	if !containsArg(gitRunner.diffArgs, "--unified=0") {
		t.Fatalf("diff args missing --unified=0: %v", gitRunner.diffArgs)
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
	summary, ok := document["summary"].(map[string]any)
	if !ok {
		t.Fatalf("JSON summary missing: %v", document)
	}
	if got := summary["functions"]; got != float64(1) {
		t.Fatalf("functions = %v, want 1; stdout=%s", got, out.String())
	}
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestRunTestsInvokedOnlyWhenRequested(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	writeCLITestProject(t)

	readOnlyRunner := &fakeTestRunner{}
	var out, errOut bytes.Buffer
	before := snapshotCLITestFiles(t)
	code := RunWithRunner([]string{"check", "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut, nil, readOnlyRunner)
	if code != 0 {
		t.Fatalf("read-only code = %d, stderr=%s", code, errOut.String())
	}
	if readOnlyRunner.called {
		t.Fatal("test runner called without --run-tests")
	}
	after := snapshotCLITestFiles(t)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("read-only analysis modified project files\nbefore=%v\nafter=%v", before, after)
	}

	runRunner := &fakeTestRunner{}
	tempBefore := tempCoverProfiles(t)
	out.Reset()
	errOut.Reset()
	code = RunWithRunner([]string{"check", "--run-tests", "--format", "json"}, &out, &errOut, nil, runRunner)
	if code != 0 {
		t.Fatalf("run-tests code = %d, stderr=%s", code, errOut.String())
	}
	tempAfter := tempCoverProfiles(t)
	if diff := tempProfileDiff(tempBefore, tempAfter); len(diff) != 0 {
		t.Fatalf("leftover coverage temp files after success: %v", diff)
	}
	if !runRunner.called {
		t.Fatal("test runner was not called with --run-tests")
	}
	if len(runRunner.args) == 0 || runRunner.args[0] != "test" {
		t.Fatalf("test runner args = %v", runRunner.args)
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

func TestRunTestsFailureExitThreeAndCleansTempProfile(t *testing.T) {
	writeCLITestProject(t)
	before := tempCoverProfiles(t)
	runner := &fakeTestRunner{err: errors.New("boom")}
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"check", "--run-tests", "--format", "json"}, &out, &errOut, nil, runner)
	if code != 3 {
		t.Fatalf("code = %d, want 3; stderr=%s", code, errOut.String())
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", out.String())
	}
	if errOut.Len() == 0 {
		t.Fatal("stderr is empty")
	}
	after := tempCoverProfiles(t)
	if diff := tempProfileDiff(before, after); len(diff) != 0 {
		t.Fatalf("leftover coverage temp files: %v", diff)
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

func writeCLITestProject(t *testing.T) string {
	t.Helper()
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
	return dir
}

func snapshotCLITestFiles(t *testing.T) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte)
	err := fs.WalkDir(os.DirFS("."), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != "." {
				files[filepath.ToSlash(path)] = nil
			}
			return nil
		}
		data, err := fs.ReadFile(os.DirFS("."), path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(path)] = data
		return nil
	})
	if err != nil {
		t.Fatalf("walk test project: %v", err)
	}
	return files
}

func tempCoverProfiles(t *testing.T) map[string]struct{} {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.TempDir(), "crap4go-cover-*.out"))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]struct{}, len(matches))
	for _, match := range matches {
		files[match] = struct{}{}
	}
	return files
}

func tempProfileDiff(before, after map[string]struct{}) []string {
	var added []string
	for name := range after {
		if _, ok := before[name]; !ok {
			added = append(added, name)
		}
	}
	sort.Strings(added)
	return added
}
