package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sh4d3x-ai/crap4go/internal/coverage"
	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
)

type fakeGitRunner struct {
	dirArgs  []string
	diffArgs []string
	diffErr  error
	diffOut  []byte
}

type fakeTestRunner struct {
	called bool
	args   []string
	err    error
}

func (f *fakeGitRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if len(args) >= 1 && args[0] == "rev-parse" {
		if len(args) >= 2 && args[1] == "--show-toplevel" {
			return []byte(".\n"), f.diffErr
		}
		if len(args) >= 3 && args[1] == "--verify" {
			return []byte("0123456789abcdef0123456789abcdef01234567\n"), f.diffErr
		}
		return []byte("\n"), f.diffErr
	}
	if len(args) > 0 && args[0] == "merge-base" {
		return []byte("89abcdef0123456789abcdef0123456789abcde0\n"), f.diffErr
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

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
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
	sourceTime := time.Unix(1_700_000_000, 0)
	profileTime := sourceTime.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "p", "a.go"), sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "coverage.out"), profileTime, profileTime); err != nil {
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

func TestConvertCoverageRangesSkipsDeletionRanges(t *testing.T) {
	t.Parallel()

	got := convertCoverageRanges(map[string][]gitscope.LineRange{
		"p/a.go": {
			{Start: 4, End: 4, Deletion: true},
			{Start: 5, End: 7},
		},
	})
	want := map[string][]coverage.LineRange{
		"p/a.go": {{Start: 5, End: 7}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("convertCoverageRanges() = %#v, want %#v", got, want)
	}
}
