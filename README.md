# crap4go

CRAP metric (complexity x coverage) quality gate for Go projects, built for CI
and AI agent loops.

## What is CRAP?

CRAP (Change Risk Anti-Patterns) scores how risky a function is to change:

```text
CRAP = CC² · (1 − coverage)³ + CC
```

`CC` is the cyclomatic complexity of the function and `coverage` is the share of
its statements executed by tests (`0` to `1`). Complex and untested functions
score high. A function fails when its score is above the threshold.

A high coverage number does not prove that tests assert anything. crap4go does
not check test quality.

## Installation

The repository is private, so both methods need read access to it. The examples
use the [GitHub CLI](https://cli.github.com/) for credentials.

With Go (the module needs Go 1.27.5; the default `GOTOOLCHAIN=auto` downloads it):

```sh
gh auth setup-git
GOPRIVATE=github.com/sh4d3x-ai/crap4go go install github.com/sh4d3x-ai/crap4go/cmd/crap4go@v0.1.0
```

`go install` puts the binary in `$(go env GOPATH)/bin`, which must be on `PATH`.
A binary built this way reports its version as `dev`.

Or download a release archive (Linux, macOS, Windows; amd64 and arm64):

```sh
gh release download v0.1.0 -R sh4d3x-ai/crap4go -p 'crap4go_*_darwin_arm64.tar.gz' -p checksums.txt
shasum -a 256 --check --ignore-missing checksums.txt
tar -xzf crap4go_*_darwin_arm64.tar.gz crap4go
```

Go must be installed to use `--run-tests`.

## Quick start

Run inside a Go module:

```sh
crap4go init               # write crap4go.yaml
crap4go check --run-tests  # run tests with coverage, then apply the gate
```

On existing code, start by gating only the functions you change:

```sh
crap4go check --run-tests --diff-base origin/main
```

Example of a failing run:

```text
CRAP · comp · cov% · function · file:line
42.00 · 6 · 0.00% · example.com/m.Grade · b.go:3
1 functions, 1 violations, max CRAP 42.00 (threshold 30)
```

To use it with a coding agent, see [docs/agent-integration.md](docs/agent-integration.md).

## Commands

| Command | Purpose |
| :--- | :--- |
| `crap4go analyze [flags] [patterns...]` | Default command. Score functions; exit `1` on any violation. |
| `crap4go check [flags]` | Run the gates enabled in the config (currently `crap`). |
| `crap4go init [--force]` | Write a default `crap4go.yaml`. |
| `crap4go version` | Print the version. |

Flags go **before** positional patterns: `crap4go analyze --run-tests ./pkg/...`.
Patterns replace the `sources` list from the config. Run `crap4go --help` for help.

| Flag | Meaning |
| :--- | :--- |
| `--config <path>` | Config file (default `crap4go.yaml` if present). |
| `--threshold <n>` | Override `crap.threshold`. |
| `--coverprofile <path>` | Override `coverage.profile` (default `coverage.out`). |
| `--run-tests` | Run `go test` to produce a fresh coverage profile. |
| `--changed` | Only changed `.go` files in the working tree, including untracked ones. |
| `--diff` | Only functions with lines changed since `HEAD`. |
| `--diff-base <ref>` | Only functions changed since the merge base with `<ref>`, including uncommitted and untracked code. |
| `--format console\|json` | Output format. |
| `--top <n>` | Console only: limit the non-violating rows. |

Tests run only with the `--run-tests` flag. `coverage.run_tests: true` in the
config does **not** run them; it only prints a warning. Without `--run-tests`,
crap4go reads an existing profile, for example one written by
`go test -coverprofile=coverage.out ./...`.

## Exit codes

| Code | Meaning |
| :--- | :--- |
| `0` | No violations. An empty diff selection also exits `0`. |
| `1` | At least one function is above the threshold. |
| `2` | Usage or configuration error, or no analyzable files matched. |
| `3` | Analysis error: parse failure, missing required profile, or failing tests. |

## Configuration

`crap4go init` writes:

```yaml
version: 1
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
  missing: zero # zero | skip
```

| Key | Meaning |
| :--- | :--- |
| `sources`, `exclude` | Path patterns; `**` matches any number of directories. |
| `crap.enabled` | Turns the `crap` gate of `check` on or off. |
| `crap.threshold` | Highest accepted score. |
| `coverage.profile` | Coverage profile to read. |
| `coverage.required` | Exit `3` when the profile is missing. If `false`, coverage counts as zero. |
| `coverage.missing` | Functions absent from the profile: `zero` scores them as untested, `skip` leaves them out and lists them as `uncovered-unknown`. |

Unknown keys are an error. Directories with their own `go.mod` are not analyzed
as part of the parent module.

The full behaviour is specified in [docs/contracts/cli.md](docs/contracts/cli.md).

## Development

```sh
make check
```

## License

[MIT](LICENSE)
