// Package cli implements the crap4go command-line interface.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func runInit(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	force := flags.Bool("force", false, "overwrite existing config")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	path := "crap4go.yaml"
	info, lstatErr := os.Lstat(path)
	if lstatErr == nil && info.Mode()&os.ModeSymlink != 0 {
		_, _ = fmt.Fprintln(stderr, "init config: refusing to write through symlink")
		return 2
	}
	_, err := os.Stat(path)
	if err == nil && !*force {
		_, _ = fmt.Fprintln(stderr, "config already exists; use --force to overwrite")
		return 2
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		_, _ = fmt.Fprintf(stderr, "init config: %v\n", err)
		return 2
	}
	if err := writeInitConfig(path); err != nil {
		_, _ = fmt.Fprintf(stderr, "init config: %v\n", err)
		return 2
	}
	_, _ = fmt.Fprintf(stdout, "created %s\n", path)
	return 0
}

func writeInitConfig(path string) error {
	defaultYAML := `version: 1
sources: ["./..."]
exclude:
  - "**/*_test.go"
  - "internal/mocks/**"
crap:
  enabled: true
  threshold: 30
coverage:
  profile: coverage.out
  run_tests: false
  required: true
  missing: zero
`
	temp, err := os.CreateTemp(".", ".crap4go.yaml-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	cleanupTemp := true
	defer func() {
		_ = temp.Close()
		if cleanupTemp {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temp.WriteString(defaultYAML); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	current, lstatErr := os.Lstat(path)
	if lstatErr == nil && current.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink")
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	cleanupTemp = false
	return nil
}
