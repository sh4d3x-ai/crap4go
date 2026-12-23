// Package cli implements the crap4go command-line interface.
package cli

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/sh4d3x-ai/crap4go/internal/gitscope"
)

// Run executes the CLI and returns a process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithVersion(args, "dev", stdout, stderr)
}

// RunWithVersion executes the CLI with the supplied build version.
func RunWithVersion(args []string, version string, stdout, stderr io.Writer) int {
	return runWithRunners(args, version, stdout, stderr, nil, nil)
}

// TestRunner executes go test for an analysis run.
type TestRunner interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// OSTestRunner executes go test on the host.
type OSTestRunner struct{}

// Run executes go test with argument arrays.
func (OSTestRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

// RunWithRunner executes the CLI with injected git and test runners.
func RunWithRunner(args []string, stdout, stderr io.Writer, gitRunner gitscope.Runner, testRunner TestRunner) int {
	return runWithRunners(args, "dev", stdout, stderr, gitRunner, testRunner)
}

func runWithRunners(args []string, version string, stdout, stderr io.Writer, gitRunner gitscope.Runner, testRunner TestRunner) int {
	if stdout == nil || stderr == nil {
		return 2
	}
	if containsVersion(args) {
		return runVersion(args, version, stdout, stderr)
	}
	command, rest := splitCommand(args)
	switch command {
	case "init":
		return runInit(rest, stdout, stderr)
	case "version":
		return runVersion(rest, version, stdout, stderr)
	case "help", "--help", "-h":
		return runHelp(stdout)
	case "analyze", "check":
		return runAnalyze(command, rest, stdout, stderr, gitRunner, testRunner)
	default:
		return runAnalyze("analyze", rest, stdout, stderr, gitRunner, testRunner)
	}
}

func containsVersion(args []string) bool {
	for _, arg := range args {
		if arg == "--version" {
			return true
		}
	}
	return false
}

func splitCommand(args []string) (string, []string) {
	if len(args) == 0 {
		return "analyze", nil
	}
	switch args[0] {
	case "analyze", "check", "init", "version", "help", "--help", "-h":
		return args[0], args[1:]
	default:
		if strings.HasPrefix(args[0], "-") {
			return "analyze", args
		}
		return "analyze", args
	}
}

func runVersion(_ []string, version string, stdout, _ io.Writer) int {
	if version == "" {
		version = "dev"
	}
	_, _ = fmt.Fprintf(stdout, "crap4go %s\n", version)
	return 0
}

func runHelp(stdout io.Writer) int {
	_, _ = io.WriteString(stdout, `crap4go - CRAP-metric Go quality gate

Usage:
  crap4go analyze [flags] [patterns...]
  crap4go check [flags]
  crap4go init [--force]
  crap4go version
  crap4go --version

Flags:
  --config <path>       Config file (default crap4go.yaml if present)
  --threshold <n>       Override crap.threshold
  --coverprofile <path> Override coverage.profile
  --run-tests           Run go test with a cover profile
  --changed             Scope to changed files
  --diff                Scope to lines changed since HEAD
  --diff-base <ref>     Scope to lines changed since ref
  --format <format>     console, json, or github (default console)
  --top <n>             Console tail limit (0 = all violations + top 10)
  --baseline <path>     Use a baseline file
  --write-baseline      Write baseline and exit 0 after a successful analysis
  --help                Show this help
  --version             Print build version
`)
	return 0
}
