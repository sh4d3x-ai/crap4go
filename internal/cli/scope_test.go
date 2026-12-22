package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	if gitRunner.diffArgs[len(gitRunner.diffArgs)-2] != "89abcdef0123456789abcdef0123456789abcde0" || gitRunner.diffArgs[len(gitRunner.diffArgs)-1] != "--" {
		t.Fatalf("diff args do not end with merge-base SHA before --: %v", gitRunner.diffArgs)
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

func TestScopeUnitsDeletionOnlyHunk(t *testing.T) {
	t.Parallel()
	units := []complexity.Unit{
		{ID: "F", File: "p/a.go", Line: 8, EndLine: 11},
		{ID: "G", File: "p/a.go", Line: 13, EndLine: 16},
	}

	tests := []struct {
		name string
		line int
		want string
	}{
		{name: "inside F", line: 9, want: "F"},
		{name: "after F", line: 11, want: ""},
		{name: "before G", line: 12, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := scopeUnits(units, false, nil, true, map[string][]gitscope.LineRange{
				"p/a.go": {{Start: tt.line, End: tt.line, Deletion: true}},
			})
			if tt.want == "" {
				if len(got) != 0 {
					t.Fatalf("scope = %#v, want no units", got)
				}
				return
			}
			if len(got) != 1 || got[0].ID != tt.want {
				t.Fatalf("scope = %#v, want %s", got, tt.want)
			}
		})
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

func runRealGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func withNestedRealGitModule(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	moduleDir := filepath.Join(root, "module")
	if err := os.MkdirAll(filepath.Join(moduleDir, "pkg"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module example.com/nested\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "coverage.out"), []byte("mode: set\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "init")
	runRealGit(t, root, "config", "user.email", "test@example.com")
	runRealGit(t, root, "config", "user.name", "Test")
	return root, moduleDir
}

func chdirRealGitTest(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func TestDiffAndDiffBaseRealGit(t *testing.T) {
	t.Run("nested untracked spaced and backslash names", testNestedUntrackedRealGit)
	t.Run("untracked under diff-base", testUntrackedDiffBaseRealGit)
	t.Run("deletion-only hunk", testDeletionOnlyRealGit)
	t.Run("unrelated merge-base history", testUnrelatedMergeBaseRealGit)
}

func testUntrackedDiffBaseRealGit(t *testing.T) {
	root, moduleDir := withNestedRealGitModule(t)
	chdirRealGitTest(t, moduleDir)
	base := filepath.Join(moduleDir, "pkg", "base.go")
	if err := os.WriteFile(base, []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "add", ".")
	runRealGit(t, root, "commit", "-m", "base")
	runRealGit(t, root, "branch", "-M", "main")

	untracked := filepath.Join(moduleDir, "pkg", "untracked.go")
	complexSource := "package pkg\n\nfunc Complex() {\n\tif true {}\n\tif true {}\n\tif true {}\n\tif true {}\n\tif true {}\n}\n"
	if err := os.WriteFile(untracked, []byte(complexSource), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--diff-base", "main", "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr=%s; stdout=%s", code, errOut.String(), out.String())
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
	summary := document["summary"].(map[string]any)
	if got := summary["functions"]; got != float64(1) {
		t.Fatalf("functions = %v, want 1 untracked function; stdout=%s", got, out.String())
	}
}

func testNestedUntrackedRealGit(t *testing.T) {
	root, moduleDir := withNestedRealGitModule(t)
	chdirRealGitTest(t, moduleDir)
	complexSource := "package pkg\n\nfunc Complex() {\n\tif true {}\n\tif true {}\n\tif true {}\n\tif true {}\n\tif true {}\n}\n"
	if err := os.WriteFile(filepath.Join(moduleDir, "pkg", "base.go"), []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "add", ".")
	runRealGit(t, root, "commit", "-m", "initial")
	spacedDir := filepath.Join(moduleDir, "pkg with space")
	if err := os.MkdirAll(spacedDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spacedDir, "new.go"), []byte(complexSource), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(moduleDir, "a\\b.go"), []byte(complexSource), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--diff", "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr=%s; stdout=%s", code, errOut.String(), out.String())
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
	summary := document["summary"].(map[string]any)
	wantFunctions := float64(2)
	if runtime.GOOS == "windows" {
		wantFunctions = 1
	}
	if got := summary["functions"]; got != wantFunctions {
		t.Fatalf("functions = %v, want %v; stdout=%s", got, wantFunctions, out.String())
	}
}

func testDeletionOnlyRealGit(t *testing.T) {
	root, moduleDir := withNestedRealGitModule(t)
	chdirRealGitTest(t, moduleDir)
	a := filepath.Join(moduleDir, "pkg", "a.go")
	if err := os.WriteFile(a, []byte("package pkg\n\nfunc F() {\n\tif true {}\n}\n\nfunc G() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "add", ".")
	runRealGit(t, root, "commit", "-m", "initial")
	if err := os.WriteFile(a, []byte("package pkg\n\nfunc F() {\n}\n\nfunc G() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--diff", "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut)
	if code != 0 && code != 1 {
		t.Fatalf("code = %d, want 0 or 1; stderr=%s; stdout=%s", code, errOut.String(), out.String())
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
	summary := document["summary"].(map[string]any)
	if got := summary["functions"]; got != float64(1) {
		t.Fatalf("functions = %v, want 1 for enclosing F; stdout=%s", got, out.String())
	}
}

func testUnrelatedMergeBaseRealGit(t *testing.T) {
	root, moduleDir := withNestedRealGitModule(t)
	chdirRealGitTest(t, moduleDir)
	complexSource := "package pkg\n\nfunc Complex() {\n\tif true {}\n\tif true {}\n\tif true {}\n\tif true {}\n\tif true {}\n}\n"
	a := filepath.Join(moduleDir, "pkg", "a.go")
	if err := os.WriteFile(a, []byte("package pkg\n\nfunc F() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "add", ".")
	runRealGit(t, root, "commit", "-m", "base")
	runRealGit(t, root, "branch", "-M", "main")
	runRealGit(t, root, "checkout", "-b", "feature")
	if err := os.WriteFile(a, []byte(complexSource), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "add", ".")
	runRealGit(t, root, "commit", "-m", "feature")
	runRealGit(t, root, "checkout", "main")
	mainGo := filepath.Join(moduleDir, "pkg", "main.go")
	if err := os.WriteFile(mainGo, []byte(complexSource), 0o600); err != nil {
		t.Fatal(err)
	}
	runRealGit(t, root, "add", ".")
	runRealGit(t, root, "commit", "-m", "main-only")
	runRealGit(t, root, "checkout", "feature")
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--diff-base", "main", "--coverprofile", "coverage.out", "--format", "json"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr=%s; stdout=%s", code, errOut.String(), out.String())
	}
	var document map[string]any
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v: %q", err, out.String())
	}
	summary := document["summary"].(map[string]any)
	if got := summary["functions"]; got != float64(1) {
		t.Fatalf("functions = %v, want 1 feature-only function; stdout=%s", got, out.String())
	}
}
