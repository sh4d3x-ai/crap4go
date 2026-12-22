package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/sh4d3x-ai/crap4go/internal/complexity"
	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
)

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
	if gitRunner.diffArgs[len(gitRunner.diffArgs)-2] != "0123456789abcdef0123456789abcdef01234567" || gitRunner.diffArgs[len(gitRunner.diffArgs)-1] != "--" {
		t.Fatalf("diff args do not end with resolved SHA before --: %v", gitRunner.diffArgs)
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

func TestDiffBaseDashValueRejectedWithoutCreatingFile(t *testing.T) {
	writeCLITestProject(t)
	const output = "should-not-exist.out"
	gitRunner := &fakeGitRunner{}
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"check", "--diff-base=--output=" + output, "--format", "json"}, &out, &errOut, gitRunner, &fakeTestRunner{})
	if code != 2 {
		t.Fatalf("code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("%s was created or stat failed unexpectedly: %v", output, err)
	}
	if len(gitRunner.dirArgs) != 0 || len(gitRunner.diffArgs) != 0 {
		t.Fatalf("git was invoked for invalid diff-base: dir=%v diff=%v", gitRunner.dirArgs, gitRunner.diffArgs)
	}
}
