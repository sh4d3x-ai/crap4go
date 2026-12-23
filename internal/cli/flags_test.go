package cli

import (
	"bytes"
	"flag"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestValueFlagsMatchAnalyzeFlagTypes(t *testing.T) {
	var opts cliOptions
	flags := flag.NewFlagSet("analyze", flag.ContinueOnError)
	registerAnalyzeFlags(flags, &opts)
	expected := make(map[string]bool)
	flags.VisitAll(func(f *flag.Flag) {
		getter, ok := f.Value.(flag.Getter)
		if !ok {
			expected[f.Name] = true
			return
		}
		if _, isBool := getter.Get().(bool); !isBool {
			expected[f.Name] = true
		}
	})
	if !reflect.DeepEqual(valueFlags, expected) {
		t.Fatalf("valueFlags = %v, want registered value flags %v", valueFlags, expected)
	}
}

func TestDashPrefixedPatternRejected(t *testing.T) {
	writeCLITestProject(t)
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--", "-exec=./pwn.sh"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if got, want := errOut.String(), "pattern must not start with '-'\n"; got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
}

func TestDashPrefixedConfigSourceRejectedWithExitTwo(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["-exec=./pwn.sh"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "analyze"} {
		t.Run(command, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run([]string{command, "--format", "json"}, &out, &errOut)
			if code != 2 {
				t.Fatalf("code = %d, want 2; stderr=%s", code, errOut.String())
			}
		})
	}
}

func TestParseAnalyzeFlagsAfterPattern(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cliOptions
	}{
		{name: "config", args: []string{"./pkg/...", "--config", "custom.yaml"}, want: cliOptions{configPath: "custom.yaml", threshold: 30, coverprofile: "coverage.out", format: "console", configSet: true}},
		{name: "threshold", args: []string{"./pkg/...", "--threshold", "10"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 10, coverprofile: "coverage.out", format: "console", thresholdSet: true}},
		{name: "coverprofile", args: []string{"./pkg/...", "--coverprofile", "profile.out"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "profile.out", format: "console", coverSet: true}},
		{name: "diff-base", args: []string{"./pkg/...", "--diff-base", "main"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "coverage.out", diffBase: "main", format: "console"}},
		{name: "top", args: []string{"./pkg/...", "--top", "5"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "coverage.out", format: "console", top: 5, topSet: true}},
		{name: "baseline", args: []string{"./pkg/...", "--baseline", "baseline.json"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "coverage.out", format: "console", baseline: "baseline.json", baselineSet: true}},
		{name: "write-baseline", args: []string{"./pkg/...", "--write-baseline"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "coverage.out", format: "console", writeBaseline: true}},
		{name: "format space-separated", args: []string{"./pkg/...", "--format", "json"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "coverage.out", format: "json", formatSet: true}},
		{name: "format equals-separated", args: []string{"./pkg/...", "--format=json"}, want: cliOptions{configPath: "crap4go.yaml", threshold: 30, coverprofile: "coverage.out", format: "json", formatSet: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			opts, patterns, err := parseAnalyzeFlags("analyze", tt.args, &stderr)
			if err != nil {
				t.Fatalf("parseAnalyzeFlags() error = %v", err)
			}
			if len(patterns) != 1 || patterns[0] != "./pkg/..." {
				t.Fatalf("patterns = %v, want [./pkg/...]", patterns)
			}
			if !reflect.DeepEqual(opts, tt.want) {
				t.Fatalf("options = %+v, want %+v", opts, tt.want)
			}
		})
	}
}

func TestParseAnalyzeFlagsUnknownFlagAfterPatternExits2(t *testing.T) {
	var stderr bytes.Buffer
	_, _, err := parseAnalyzeFlags("analyze", []string{"./pkg/...", "--unknown"}, &stderr)
	if err == nil {
		t.Fatal("parseAnalyzeFlags() error = nil, want unknown flag error")
	}
	if !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("error = %q, want unknown flag error", err.Error())
	}
}

func TestParseAnalyzeFlagsDoubleDashPreservesPositionalError(t *testing.T) {
	var stderr bytes.Buffer
	_, _, err := parseAnalyzeFlags("analyze", []string{"--", "-bad"}, &stderr)
	if err == nil {
		t.Fatal("parseAnalyzeFlags() error = nil, want positional pattern error")
	}
	if err.Error() != "pattern must not start with '-'" {
		t.Fatalf("error = %q, want %q", err.Error(), "pattern must not start with '-'")
	}
}
