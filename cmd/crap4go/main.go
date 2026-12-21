// Package main provides the crap4go executable entry point.
package main

import (
	"os"

	"github.com/sh4d3x-ai/crap4go/internal/cli"
)

var version = "dev"

func main() {
	os.Exit(cli.RunWithVersion(os.Args[1:], version, os.Stdout, os.Stderr))
}
