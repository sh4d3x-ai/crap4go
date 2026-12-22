package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	tests := []struct {
		name      string
		profile   string
		floor     string
		wantCode  int
		wantError string
	}{
		{name: "below floor", profile: "mode: set\npkg/a.go:1.1,1.2 3 1\npkg/b.go:1.1,1.2 1 0\n", floor: "80", wantCode: 1, wantError: "75.00%"},
		{name: "below floor precision", profile: "mode: set\npkg/a.go:1.1,1.2 1999 1\npkg/b.go:1.1,1.2 501 0\n", floor: "80", wantCode: 1, wantError: "79.96%"},
		{name: "exactly floor", profile: "mode: set\npkg/a.go:1.1,1.2 4 1\npkg/b.go:1.1,1.2 1 0\n", floor: "80", wantCode: 0},
		{name: "empty profile", profile: "mode: set\n", floor: "80", wantCode: 1, wantError: "no statements"},
		{name: "non-numeric count", profile: "mode: set\npkg/a.go:1.1,1.2 3 nope\n", floor: "80", wantCode: 1, wantError: "execution count"},
		{name: "invalid floor abc", profile: "mode: set\n", floor: "abc", wantCode: 2, wantError: "invalid coverage floor"},
		{name: "invalid floor NaN", profile: "mode: set\n", floor: "NaN", wantCode: 2, wantError: "invalid coverage floor"},
		{name: "invalid floor negative", profile: "mode: set\n", floor: "-1", wantCode: 2, wantError: "invalid coverage floor"},
		{name: "invalid floor over 100", profile: "mode: set\n", floor: "101", wantCode: 2, wantError: "invalid coverage floor"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := filepath.Join(dir, "coverage.out")
			if err := os.WriteFile(profile, []byte(tt.profile), 0o600); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer
			code := run([]string{tt.floor}, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("run() code = %d, want %d; stderr = %s", code, tt.wantCode, stderr.String())
			}
			if tt.wantError != "" && !strings.Contains(stderr.String(), tt.wantError) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantError)
			}
		})
	}
}

func TestReadProfileMalformedLine(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.WriteFile(filepath.Join(dir, "coverage.out"), []byte("mode: set\nmalformed line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err = readProfile()
	if err == nil {
		t.Fatal("readProfile() error = nil, want malformed line error")
	}
	if !strings.Contains(err.Error(), "line 2") {
		t.Errorf("readProfile() error = %q, want line 2", err)
	}
}
