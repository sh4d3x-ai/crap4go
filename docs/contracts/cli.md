# CLI Contract — crap4go

Canonical user-facing contract (`AGENTS.md` P2). Golden tests in `internal/contract/` keep `--help` output and JSON schema v1 synchronized with this file.

## 1. Commands

| Command | Purpose |
| :--- | :--- |
| `crap4go analyze [flags] [patterns...]` | Default command. Compute CRAP scores per function; exit `1` on any violation. |
| `crap4go check [flags]` | Run gates enabled in config (MVP: `crap` only); exit `1` on failure. |
| `crap4go init [--force]` | Write default `crap4go.yaml` in current directory; refuses overwrite without `--force`. |
| `crap4go version` / `--version` | Print build version (injected via `-ldflags "-X main.version=..."`). |

## 2. Flags (`analyze` and `check`)

| Flag | Type | Default | Meaning |
| :--- | :--- | :--- | :--- |
| `--config` | `string` | `crap4go.yaml` (if present) | Path to YAML config file. |
| `--threshold` | `float64` | `30` | Override `crap.threshold`. |
| `--coverprofile` | `string` | `coverage.out` | Override `coverage.profile`. |
| `--run-tests` | `bool` | `false` | Run `go test -coverprofile=<tmp> <patterns>` before analysis. |
| `--changed` | `bool` | `false` | Scope to git working tree changes (staged + unstaged + untracked `.go`). |
| `--diff` | `bool` | `false` | Scope to functions with lines changed since `HEAD`. |
| `--diff-base` | `string` | `""` | Scope to functions with lines changed since `<ref>`. |
| `--format` | `string` | `console` | Output format: `console` or `json`. |
| `--top` | `int` | `0` | Console only: limit non-violating tail (`0` = all violations + top 10). |

Precedence: `flag -> config -> default`. Unknown flags or unknown config keys exit `2`.
Positional `[patterns...]` replace config `sources` for both source analysis and
`--run-tests`; if omitted, config `sources` are used. `**` matches zero or more
path segments in `exclude` and `sources`/positional patterns (for example,
`internal/mocks/**` and `a/**/c.go`). Subdirectories below the module root with
their own `go.mod` are skipped. `.` and `./` select the whole module.
Matching zero analyzable `.go` files
exits `2`; the diagnostic names the selection and notes that nested modules are
skipped. A malformed source or exclude pattern exits `2`. Positional patterns,
`sources`, and `exclude` accept `/` or `\` as path separators. empty `--changed`/`--diff*` on a valid source selection exits `0`.
`--diff` compares the working tree against `HEAD`; `--diff-base <ref>` compares the working tree against `git merge-base <ref> HEAD`. Both include all functions in untracked, non-ignored `.go` files and select functions containing deletion-only hunks without selecting unrelated neighbours.
Positional patterns and `--diff-base` values that start with `-` are usage errors and exit `2`.
`crap4go init` and `crap4go init --force` refuse to write through a symlinked
`crap4go.yaml` and exit `2`.
The init template writes only `crap.threshold` (the canonical key); it does not
write a top-level `threshold` key.
`coverage.run_tests: true` in `crap4go.yaml` does not enable test execution; only the
CLI `--run-tests` flag runs `go test`. An ignored config setting produces a warning on stderr.
For config thresholds, `crap.threshold` is the canonical key. The legacy top-level
`threshold` key remains accepted for compatibility, emits a deprecation warning
on stderr, and is used only when `crap.threshold` is omitted. When both keys are
explicitly set, `crap.threshold` takes precedence. Relative
`--config` and `--coverprofile` paths are resolved from the current directory
first and then from the Go module root; absolute paths are used as-is.
When an existing configured coverage profile is older than any analyzed source file, stderr emits one deterministic warning: `warning: coverage profile %s is older than analyzed source (%s); re-run tests to refresh`. The profile path is module-relative when it is inside the module, or the profile base name when it is outside the module or `filepath.Rel` fails; the source path is the first lexicographically sorted stale module-relative source path. No timestamps or absolute paths are printed. This warning does not affect stdout or the exit code, and `--run-tests` does not emit it because it generates a fresh temporary profile.

## 3. Config File (`crap4go.yaml`)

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

## 4. Output Formats

### Console (`--format console`)
- Table columns: `CRAP · comp · cov% · function · file:line` (violations first).
- Summary line: `N functions, M violations, max CRAP X (threshold T)`.
- ANSI color only when `stdout` is a TTY and `NO_COLOR` is unset.
- With `coverage.missing: skip`, print each omitted unit after the summary line as `uncovered-unknown: <id> · <file>:<line>`.

### JSON (`--format json`)
`stdout` carries only this JSON document; diagnostics go to `stderr`.
When `coverage.missing: skip`, the optional top-level `uncovered_unknown` array lists omitted units as `{"id","file","line"}` objects. It is omitted when no units are skipped, and its entries are sorted by `file`, `line`, and `id`.

```json
{
  "schema": 1,
  "threshold": 30,
  "summary": {
    "functions": 1,
    "violations": 0,
    "max_crap": 17.1
  },
  "entries": [
    {
      "id": "example.com/m/pkg.(*T).Do",
      "file": "pkg/t.go",
      "line": 12,
      "complexity": 7,
      "coverage": 0.42,
      "crap": 17.1,
      "violation": false
    }
  ],
  "uncovered_unknown": [
    {
      "id": "example.com/m/pkg.Skip",
      "file": "pkg/skip.go",
      "line": 8
    }
  ]
}
```

Sort order: `crap` descending, `file` ascending, `line` ascending, `id` ascending.

### JSON Schema v1

The JSON document validates against JSON Schema draft 2020-12:

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://crap4go.dev/schemas/report/v1.json",
  "type": "object",
  "required": ["schema", "threshold", "summary", "entries"],
  "additionalProperties": false,
  "properties": {
    "schema": { "const": 1 },
    "threshold": { "type": "number", "minimum": 0 },
    "summary": {
      "type": "object",
      "required": ["functions", "violations", "max_crap"],
      "additionalProperties": false,
      "properties": {
        "functions": { "type": "integer", "minimum": 0 },
        "violations": { "type": "integer", "minimum": 0 },
        "max_crap": { "type": "number", "minimum": 0 }
      }
    },
    "entries": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["id", "file", "line", "complexity", "coverage", "crap", "violation"],
        "additionalProperties": false,
        "properties": {
          "id": { "type": "string", "minLength": 1 },
          "file": { "type": "string", "minLength": 1 },
          "line": { "type": "integer", "minimum": 1 },
          "complexity": { "type": "integer", "minimum": 1 },
          "coverage": { "type": "number", "minimum": 0, "maximum": 1 },
          "crap": { "type": "number", "minimum": 0 },
          "violation": { "type": "boolean" }
        }
      }
    },
    "uncovered_unknown": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["id", "file", "line"],
        "additionalProperties": false,
        "properties": {
          "id": { "type": "string", "minLength": 1 },
          "file": { "type": "string", "minLength": 1 },
          "line": { "type": "integer", "minimum": 1 }
        }
      }
    }
  }
}
```

## 5. Exit Codes

| Code | Meaning |
| :--- | :--- |
| `0` | Success, no violations. |
| `1` | Gate failed (at least one function has `CRAP > threshold`). |
| `2` | Usage or config error (unknown flag/key, invalid value, matching zero analyzable files, `--changed`/`--diff*` outside git repo). |
| `3` | Analysis error (Go parse failure, required coverage profile missing, `go test` failed under `--run-tests`). |
