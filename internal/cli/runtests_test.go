package cli

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestConfigRunTestsIgnoredByCLI(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["./..."]
coverage:
  profile: coverage.out
  run_tests: true
  required: true
  missing: zero
`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "analyze"} {
		t.Run(command, func(t *testing.T) {
			runner := &fakeTestRunner{}
			var out, errOut bytes.Buffer
			code := RunWithRunner([]string{command, "--format", "json"}, &out, &errOut, nil, runner)
			if code != 0 {
				t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
			}
			if runner.called {
				t.Fatal("go test ran from coverage.run_tests without --run-tests")
			}
			if !strings.Contains(errOut.String(), "run_tests") {
				t.Fatalf("missing warning for ignored run_tests: %q", errOut.String())
			}
		})
	}
}

func TestRunTestsInvokedOnlyWhenRequested(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)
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

func TestPositionalPatternNarrowsAnalysisAndRunTests(t *testing.T) {
	writeCLITestProject(t)
	if err := os.Mkdir("a", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("a/a.go", []byte("package a\nfunc A() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeTestRunner{}
	var out, errOut bytes.Buffer
	code := RunWithRunner([]string{"analyze", "--run-tests", "--format", "json", "./a"}, &out, &errOut, nil, runner)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%s", code, errOut.String())
	}
	if !runner.called {
		t.Fatal("go test runner was not called")
	}
	if !containsArg(runner.args, "./a") {
		t.Fatalf("go test args = %v, want ./a", runner.args)
	}
	if strings.Contains(out.String(), "example.com/test/p.") {
		t.Fatalf("stdout analyzed source outside ./a: %s", out.String())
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
