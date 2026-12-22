// Package main checks that a Go coverage profile meets a statement coverage floor.
package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: checkcoverage <minimum-percent>")
		return 2
	}
	minimum, err := strconv.ParseFloat(args[0], 64)
	if err != nil || math.IsNaN(minimum) || minimum < 0 || minimum > 100 {
		_, _ = fmt.Fprintf(stderr, "invalid coverage floor %q\n", args[0])
		return 2
	}
	covered, statements, err := readProfile()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "check coverage: %v\n", err)
		return 1
	}
	if statements == 0 {
		_, _ = fmt.Fprintln(stderr, "check coverage: coverage profile has no statements")
		return 1
	}
	percent := float64(covered) * 100 / float64(statements)
	if percent < minimum {
		_, _ = fmt.Fprintf(stderr, "statement coverage %.2f%% is below floor %.2f%%\n", percent, minimum)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "statement coverage %.2f%% (floor %.2f%%)\n", percent, minimum)
	return 0
}

func readProfile() (covered, statements int, err error) {
	data, err := os.ReadFile("coverage.out")
	if err != nil {
		return 0, 0, err
	}
	for lineNumber, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "mode:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return 0, 0, fmt.Errorf("malformed coverage profile line %d: got %d fields, want 3", lineNumber+1, len(fields))
		}
		numStatements, parseErr := strconv.Atoi(fields[1])
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse statement count: %w", parseErr)
		}
		count, parseErr := strconv.Atoi(fields[2])
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse execution count: %w", parseErr)
		}
		statements += numStatements
		if count > 0 {
			covered += numStatements
		}
	}
	return covered, statements, nil
}
