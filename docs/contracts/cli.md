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
| `--format` | `string` | `console` | Output format: `console`, `json`, or `github`. |
| `--top` | `int` | `0` | Console only: limit non-violating tail (`0` = all violations + top 10). |
| `--baseline` | `string` | `""` | Apply a baseline file, matched by unit ID. A missing explicit file exits `2`. |
| `--write-baseline` | `bool` | `false` | Write violations from the current run to the resolved baseline path. Exit `1` if a `check` coverage gate fails, otherwise exit `0` after successful analysis. |

Precedence: `flag -> config -> default`. Unknown flags or unknown config keys exit `2`.
Flags may appear before or after positional `[patterns...]`; `--` ends flag parsing,
and arguments after `--` are always treated as positional patterns. A positional
pattern starting with `-` after `--` exits `2` with `pattern must not start with '-'`.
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
  severity: error
  overrides:
    - path: "internal/**"
      threshold: 50
      severity: warning
coverage:
  profile: coverage.out
  run_tests: false
  required: true
  missing: zero # zero | skip
  min_total: 80 # optional; number in [0, 100]
  min_changed: 90 # optional; number in [0, 100]
tests:
  no_assertions:
    enabled: false
    severity: warning # warning | error
    exclude: [] # optional per-gate glob patterns
baseline:
  file: "" # optional; default "" means .crap4go-baseline.json for --write-baseline
```

`crap.severity` is `error` or `warning` and defaults to `error`.
`crap.overrides` is an ordered list of `{path, threshold, severity}` entries.
The first entry whose `path` matches a unit sets that unit's threshold and severity;
otherwise `crap.threshold` and `crap.severity` apply. `--threshold` changes only the
fallback threshold and does not replace explicit overrides. Override thresholds
and `crap.threshold` must be finite and >= 0. Paths must be non-empty valid globs.
An override without `severity` is forced to `error` even if `crap.severity` is `warning`.

`coverage.min_total` is optional and unset by default. In `crap4go check`,
when it is configured and total statement coverage is below the minimum,
the command exits `1` and prints both percentages to stderr:
`total coverage 80.00% is below minimum 90.00%`.
It does not affect `crap4go analyze`. A missing required coverage profile
still exits `3` before the minimum-coverage gate is evaluated.
With `coverage.required: false` and a missing profile, total coverage is 0%;
`check` exits `1` when `coverage.min_total` is set above 0. The comparison uses
the unrounded percentage, while diagnostic and summary percentages are rounded
to two decimals.

`coverage.min_changed` is optional and unset by default. It applies only to
`crap4go check` runs with `--diff` or `--diff-base`. It compares statement
coverage of blocks overlapping changed lines. A changed statement total of zero
passes and reports `100.00%`; otherwise a percentage below the configured
minimum exits `1` and prints
`changed-line coverage 80.00% is below minimum 90.00%` to stderr.
Without `--diff`/`--diff-base`, `coverage.min_changed` is a no-op. A missing
required coverage profile still exits `3` before coverage gates are evaluated.
Deletion-only hunks have no changed new-file lines and are omitted from changed-line
coverage. The gate compares the unrounded changed-line percentage; diagnostics and
summary percentages are rounded to two decimals.

`tests.no_assertions.enabled` defaults to `false`. When enabled in `crap4go check`,
top-level `Test*` functions in `*_test.go` files are inspected for a failure path.
Finding diagnostics are emitted to stderr as deterministic
`warning: test <name> has no assertion (<file>:<line>)` or
`error: test <name> has no assertion (<file>:<line>)` messages. Findings do not
change stdout or `--format json` output. Severity defaults to `warning`;
`error` severity exits `1` when findings exist and no existing CRAP or coverage
gate has already failed. `tests.no_assertions.exclude` contains optional glob
patterns for files to skip. `TestMain` and `Fuzz*` targets are exempt.
Top-level `exclude` patterns are also applied to this gate, except the default
`**/*_test.go` exclusion is bypassed so test files can be inspected.
A parse failure in any selected test file exits `3` unless an earlier gate has
already failed; in that case, the earlier exit code wins (exit `1` for a CRAP or
coverage violation, or exit `2` for a baseline error). This precedence applies
even when `tests.no_assertions.severity` is `warning`.
For this gate, a failure path is:
- a direct `panic` call;
- a call to `Error`, `Errorf`, `Fatal`, `Fatalf`, `Fail`, or `FailNow` on a `*testing.T` test receiver or subtest receiver;
- a call to an exact assertion package (`assert`, `require`, `qt`, or Gomega) on an imported package identifier;
- a helper call that receives a test `*testing.T` value;
- a `cmp.Diff` call only when its result is passed directly to a failure-capable call or otherwise reaches a failure call through a used result variable.
Bare `cmp.Diff` results, `_ = cmp.Diff(...)`, and `cmp.Diff(...)` comparisons with empty or unrelated bodies do not count.
Address-of test receiver arguments (for example, `helper(&t)`) receive the tracked `*testing.T` value.

Known limitations: dot-imported Gomega `Expect`, `Eventually`, and `Consistently` calls are not detected;
block-scoped shadowing is applied to the whole block rather than from the declaration onward;
helpers that do not receive a test `*testing.T` value are not inspected;
assertion-package matching uses the last segment of the import path.

`baseline.file` is optional and defaults to `""`. `--baseline` overrides
`baseline.file`. `--write-baseline` writes the baseline to `--baseline` when
explicit, otherwise `baseline.file`, otherwise `.crap4go-baseline.json`.
A configured `baseline.file` that is missing exits `2`; an explicit missing
`--baseline` file also exits `2`. The default empty `baseline.file` enables no
baseline for normal runs and resolves to `.crap4go-baseline.json` for writes.
The baseline is deterministic JSON with `schema: 1`, entries sorted by `file`
then `id`, and fields `id`, `file`, `crap`, `complexity`, and `coverage`.
Baseline writes are atomic, mode `0600`, and refuse symlinks (exit `2`).
Matching uses `Unit.ID`; a violation is baselined when
`round2(current.CRAP) <= round2(baseline.CRAP)`. New or worsened violations
fail the gate. Baselined violations do not count as active violations.

## 4. Output Formats

### Console (`--format console`)
- Table columns: `CRAP · comp · cov% · function · file:line` (violations first).
- Table warning violations are prefixed with `[warn]`.
- Baselined entries render in the non-violating tail with `[baselined]`.
- Summary line: `N functions, M violations[, W warnings], max CRAP X (threshold T)`.
- When `coverage.min_total` is configured, append
  `total coverage: X% (minimum Y%)` after the CRAP summary line.
- Under `--diff` or `--diff-base`, when changed-line coverage is reported, print
  `changed-line coverage: X%` after the CRAP summary line and append
  `(minimum Y%)` when `coverage.min_changed` is configured for `check`.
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
    "warnings": 1,
    "baselined_violations": 2,
    "max_crap": 17.1,
    "changed_coverage": 80,
    "min_changed_coverage": 90
  },
  "entries": [
    {
      "id": "example.com/m/pkg.(*T).Do",
      "file": "pkg/t.go",
      "line": 12,
      "complexity": 7,
      "coverage": 0.42,
      "crap": 17.1,
      "violation": true,
      "baselined": true,
      "threshold": 30,
      "severity": "warning"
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

### GitHub Actions (`--format github`)
Emit one workflow command per violation and omit non-violating entries. Violations are sorted by `crap` descending, `file`, `line`, and `id`.
Warning-severity violations emit `::warning` annotations; error-severity violations emit `::error` annotations.

```text
::error file=<escapedFile>,line=<line>,title=CRAP violation::<escapedID> CRAP <crap> exceeds threshold <threshold> (complexity=<comp>, coverage=<cov>%)
::warning file=<escapedFile>,line=<line>,title=CRAP warning::<escapedID> CRAP <crap> exceeds threshold <threshold> (complexity=<comp>, coverage=<cov>%)
```

Property values escape `%`, `\r`, `\n`, `:`, and `,`. Message text escapes `%`, `\r`, and `\n`. Default console and JSON output and JSON Schema v1 are unchanged.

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
        "warnings": { "type": "integer", "minimum": 0 },
        "baselined_violations": { "type": "integer", "minimum": 0 },
        "max_crap": { "type": "number", "minimum": 0 },
        "total_coverage": { "type": "number", "minimum": 0, "maximum": 100 },
        "min_total_coverage": { "type": "number", "minimum": 0, "maximum": 100 },
        "changed_coverage": { "type": "number", "minimum": 0, "maximum": 100 },
        "min_changed_coverage": { "type": "number", "minimum": 0, "maximum": 100 }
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
          "violation": { "type": "boolean" },
          "baselined": { "type": "boolean" },
          "threshold": { "type": "number", "minimum": 0 },
          "severity": { "enum": ["error", "warning"] }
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
| `1` | Gate failed (CRAP violation, total coverage below minimum, or test assertions configured as `error`). Existing gate failures retain exit precedence. |
| `2` | Usage or config error (unknown flag/key, invalid value, matching zero analyzable files, `--changed`/`--diff*` outside git repo). |
| `3` | Analysis error (Go parse failure, required coverage profile missing, `go test` failed under `--run-tests`). |
