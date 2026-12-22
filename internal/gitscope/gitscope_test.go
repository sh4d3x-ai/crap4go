package gitscope

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
)

func TestOSRunnerRunGitVersion(t *testing.T) {
	t.Parallel()

	out, err := (OSRunner{}).Run(context.Background(), t.TempDir(), "--version")
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !strings.HasPrefix(string(out), "git version ") {
		t.Fatalf("Run() output = %q, want prefix %q", string(out), "git version ")
	}
}

func TestConsumeHunkLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		line         string
		remainingOld int
		remainingNew int
		wantOld      int
		wantNew      int
		wantInHunk   bool
	}{
		{name: "removed line", line: "-removed", remainingOld: 2, remainingNew: 1, wantOld: 1, wantNew: 1, wantInHunk: true},
		{name: "context line", line: " context", remainingOld: 1, remainingNew: 1, wantOld: 0, wantNew: 0, wantInHunk: false},
		{name: "no newline marker", line: "\\ No newline at end of file", remainingOld: 1, remainingNew: 1, wantOld: 1, wantNew: 1, wantInHunk: true},
		{name: "added marker inside hunk", line: "+++ y", remainingOld: 1, remainingNew: 1, wantOld: 1, wantNew: 0, wantInHunk: true},
		{name: "hunk completion", line: "+added", remainingOld: 0, remainingNew: 1, wantOld: 0, wantNew: 0, wantInHunk: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			parser := diffParser{
				inHunk:       true,
				remainingOld: tt.remainingOld,
				remainingNew: tt.remainingNew,
			}

			parser.consumeHunkLine(tt.line)

			if parser.remainingOld != tt.wantOld {
				t.Errorf("remainingOld = %d, want %d", parser.remainingOld, tt.wantOld)
			}
			if parser.remainingNew != tt.wantNew {
				t.Errorf("remainingNew = %d, want %d", parser.remainingNew, tt.wantNew)
			}
			if parser.inHunk != tt.wantInHunk {
				t.Errorf("inHunk = %v, want %v", parser.inHunk, tt.wantInHunk)
			}
		})
	}
}

type fakeRunner struct {
	responses map[string][]byte
	errs      map[string]error
	dirs      []string
	args      [][]string
}

func (f *fakeRunner) Run(_ context.Context, dir string, args ...string) ([]byte, error) {
	f.dirs = append(f.dirs, dir)
	f.args = append(f.args, append([]string(nil), args...))
	key := fmt.Sprint(args)
	if err := f.errs[key]; err != nil {
		return nil, err
	}
	return f.responses[key], nil
}

func TestChangedFilesRenamesUntrackedAndErrors(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{
		responses: map[string][]byte{
			fmt.Sprint([]string{"rev-parse", "--show-toplevel"}):                            []byte("/repo\n"),
			fmt.Sprint([]string{"rev-parse", "--show-prefix"}):                              []byte("module/\n"),
			fmt.Sprint([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}): []byte("M  module/go/a.go\x00?? module/go/new.go\x00R  module/go/newname.go\x00module/go/old.go\x00"),
		},
		errs: map[string]error{},
	}
	files, err := ChangedFiles(context.Background(), r, "/repo")
	if err != nil {
		t.Fatalf("ChangedFiles() error = %v", err)
	}
	if _, ok := files["go/a.go"]; !ok {
		t.Error("missing modified file")
	}
	if _, ok := files["go/new.go"]; !ok {
		t.Error("missing untracked Go file")
	}
	if _, ok := files["go/newname.go"]; !ok {
		t.Error("missing renamed new path")
	}
	if _, ok := files["go/old.go"]; ok {
		t.Error("old rename path unexpectedly included")
	}
	for _, dir := range r.dirs {
		if dir != "/repo" {
			t.Errorf("git dir = %q, want /repo", dir)
		}
	}
}

func TestChangedLines(t *testing.T) {
	t.Parallel()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	r := &fakeRunner{responses: map[string][]byte{
		fmt.Sprint([]string{"rev-parse", "--show-toplevel"}):                               []byte("/repo\n"),
		fmt.Sprint([]string{"rev-parse", "--show-prefix"}):                                 []byte("\n"),
		fmt.Sprint([]string{"rev-parse", "--verify", "--end-of-options", "HEAD^{commit}"}): []byte(sha + "\n"),
		fmt.Sprint([]string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=0", "--end-of-options", sha, "--"}): []byte("diff --git a/a.go b/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n+++ y\n@@ -10 +10 @@\n"),
	}, errs: map[string]error{}}
	ranges, err := ChangedLines(context.Background(), r, "/repo", "HEAD")
	if err != nil {
		t.Fatalf("ChangedLines() error = %v", err)
	}
	if len(ranges["a.go"]) != 2 ||
		ranges["a.go"][0].Start != 1 || ranges["a.go"][0].End != 2 ||
		ranges["a.go"][1].Start != 10 || ranges["a.go"][1].End != 10 {
		t.Fatalf("ranges = %#v", ranges)
	}
	if bytes.Contains([]byte(fmt.Sprint(r.args)), []byte("sh ")) {
		t.Fatal("shell-like argument found")
	}
}

func TestChangedLinesDeletionQuotedAndMultiFile(t *testing.T) {
	t.Parallel()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	diffArgs := []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=0", "--end-of-options", sha, "--"}
	r := &fakeRunner{responses: map[string][]byte{
		fmt.Sprint([]string{"rev-parse", "--show-toplevel"}):                               []byte("/repo\n"),
		fmt.Sprint([]string{"rev-parse", "--show-prefix"}):                                 []byte("module/\n"),
		fmt.Sprint([]string{"rev-parse", "--verify", "--end-of-options", "HEAD^{commit}"}): []byte(sha + "\n"),
		fmt.Sprint(diffArgs): []byte("diff --git a/module/pkg/a.go b/module/pkg/a.go\n+++ b/module/pkg/a.go\n@@ -5,0 +6 @@\n@@ -10 +10,0 @@\ndiff --git a/module/old.go b/dev/null\n+++ /dev/null\n@@ -20 +0,0 @@\ndiff --git a/module/quoted.go b/module/quoted.go\n+++ b/module/\"pkg space.go\"\n@@ -1 +1,2 @@\n"),
	}, errs: map[string]error{}}

	ranges, err := ChangedLines(context.Background(), r, "/repo/module", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(ranges["pkg/a.go"]) != 2 ||
		ranges["pkg/a.go"][0].Start != 6 ||
		ranges["pkg/a.go"][1].Start != 10 ||
		!ranges["pkg/a.go"][1].Deletion {
		t.Fatalf("ranges for a.go = %#v", ranges["pkg/a.go"])
	}
	if len(ranges["old.go"]) != 0 {
		t.Fatalf("deletion unexpectedly produced ranges: %#v", ranges["old.go"])
	}
	if len(ranges["pkg space.go"]) != 1 {
		t.Fatalf("quoted/multi-file ranges = %#v", ranges)
	}
}

func TestChangedLinesIncludesUntrackedAndMergeBase(t *testing.T) {
	t.Parallel()
	const (
		resolved  = "0123456789abcdef0123456789abcdef01234567"
		mergeBase = "89abcdef0123456789abcdef0123456789abcde0"
	)
	r := &fakeRunner{responses: map[string][]byte{
		fmt.Sprint([]string{"rev-parse", "--show-toplevel"}):                               []byte("/repo\n"),
		fmt.Sprint([]string{"rev-parse", "--show-prefix"}):                                 []byte("\n"),
		fmt.Sprint([]string{"rev-parse", "--verify", "--end-of-options", "main^{commit}"}): []byte(resolved + "\n"),
		fmt.Sprint([]string{"merge-base", resolved, "HEAD"}):                               []byte(mergeBase + "\n"),
		fmt.Sprint([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}):    []byte("?? pkg/new.go\x00"),
		fmt.Sprint([]string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=0", "--end-of-options", mergeBase, "--"}): []byte(""),
	}, errs: map[string]error{}}

	ranges, err := ChangedLines(context.Background(), r, "/repo", "main")
	if err != nil {
		t.Fatal(err)
	}
	got := ranges["pkg/new.go"]
	if len(got) != 1 || got[0].Start != 1 || got[0].End != math.MaxInt || got[0].Deletion {
		t.Fatalf("untracked ranges = %#v", got)
	}
}

func TestChangedFilesStripsModuleGitPrefix(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{responses: map[string][]byte{
		fmt.Sprint([]string{"rev-parse", "--show-toplevel"}):                            []byte("/repo\n"),
		fmt.Sprint([]string{"rev-parse", "--show-prefix"}):                              []byte("services/api/\n"),
		fmt.Sprint([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}): []byte("M  services/api/pkg/a.go\x00"),
	}, errs: map[string]error{}}
	files, err := ChangedFiles(context.Background(), r, "/repo/services/api")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["pkg/a.go"]; !ok {
		t.Fatalf("files = %#v, want module-relative pkg/a.go", files)
	}
}

func TestChangedFilesSkipsOutsideModulePrefixAndKeepsRawStatusPath(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("backslash is not used as a literal git status separator on Windows")
	}
	r := &fakeRunner{responses: map[string][]byte{
		fmt.Sprint([]string{"rev-parse", "--show-toplevel"}): []byte("/repo\n"),
		fmt.Sprint([]string{"rev-parse", "--show-prefix"}):   []byte("services/api/\n"),
		fmt.Sprint([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}): []byte(
			"?? services/api/a\\b.go\x00?? services/api/sub/pkg/x.go\x00?? outside/pkg/x.go\x00M  outside/pkg/x.go\x00",
		),
	}, errs: map[string]error{}}
	files, err := ChangedFiles(context.Background(), r, "/repo/services/api")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["a\\b.go"]; !ok {
		t.Fatalf("files = %#v, want raw backslash name", files)
	}
	if _, ok := files["sub/pkg/x.go"]; !ok {
		t.Fatalf("files = %#v, want module-relative sub/pkg/x.go", files)
	}
	if _, ok := files["outside/pkg/x.go"]; ok {
		t.Fatalf("files = %#v, outside module path was included", files)
	}
	if _, ok := files["pkg/x.go"]; ok {
		t.Fatalf("files = %#v, outside path collided with module-relative pkg/x.go", files)
	}
}

func TestChangedLinesSkipsOutsideModulePrefixAndKeepsRawStatusPath(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("backslash is not used as a literal git status separator on Windows")
	}
	const sha = "0123456789abcdef0123456789abcdef01234567"
	diffArgs := []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=0", "--end-of-options", sha, "--"}
	r := &fakeRunner{responses: map[string][]byte{
		fmt.Sprint([]string{"rev-parse", "--show-toplevel"}):                               []byte("/repo\n"),
		fmt.Sprint([]string{"rev-parse", "--show-prefix"}):                                 []byte("services/api/\n"),
		fmt.Sprint([]string{"rev-parse", "--verify", "--end-of-options", "HEAD^{commit}"}): []byte(sha + "\n"),
		fmt.Sprint(diffArgs): []byte(
			"diff --git a/services/api/sub/pkg/x.go b/services/api/sub/pkg/x.go\n+++ b/services/api/sub/pkg/x.go\n@@ -1 +1 @@\n" +
				"diff --git a/outside/pkg/x.go b/outside/pkg/x.go\n+++ b/outside/pkg/x.go\n@@ -1 +1 @@\n",
		),
		fmt.Sprint([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}): []byte(
			"?? services/api/a\\b.go\x00?? outside/pkg/x.go\x00",
		),
	}, errs: map[string]error{}}
	ranges, err := ChangedLines(context.Background(), r, "/repo/services/api", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ranges["a\\b.go"]; !ok {
		t.Fatalf("ranges = %#v, want raw backslash name", ranges)
	}
	if _, ok := ranges["sub/pkg/x.go"]; !ok {
		t.Fatalf("ranges = %#v, want module-relative sub/pkg/x.go", ranges)
	}
	if _, ok := ranges["outside/pkg/x.go"]; ok {
		t.Fatalf("ranges = %#v, outside module path was included", ranges)
	}
	if _, ok := ranges["pkg/x.go"]; ok {
		t.Fatalf("ranges = %#v, outside path collided with module-relative pkg/x.go", ranges)
	}
}
