# Feature ADR #29: Stronger Checks Against Weak Tests and Uneven Code

Parent Feature: [#29](https://github.com/sh4d3x-ai/crap4go/issues/29)

## 1. Overview

Strengthen `crap4go` quality gates beyond a single global CRAP threshold across three tasks:
- **#32**: Enforce optional `coverage.min_total` (`[0, 100]`) in `crap4go check` using `coverage.TotalStatementCoverage(blocks)`, preserving exit `3` on missing required profiles.
- **#31**: Support `crap.severity` (`error | warning`) and ordered `crap.overrides` (`{path, threshold, severity}`) matched via `complexity.MatchPattern`, without failing exit `1` on warning-only violations.
- **#30**: Detect `Test*` functions without assertions in `crap4go check` via AST analysis (`tests.no_assertions.{enabled,severity,exclude}`), exempting `TestMain` and `Fuzz*` targets.

## 2. Contract & Architecture Decisions

```mermaid
flowchart TD
    Cfg["crap4go.yaml"] -->|"coverage.min_total"| MinCov["check: TotalStatementCoverage >= min_total"]
    Cfg -->|"crap.overrides + crap.severity"| Eval["score.Evaluate (per-unit threshold & severity)"]
    Cfg -->|"tests.no_assertions (enabled, severity, exclude)"| TestAST["complexity.AnalyzeTestAssertions (*_test.go)"]
    Eval -->|"--format console|json|github"| Report["internal/report (omitempty JSON fields)"]
    TestAST -->|"stderr diagnostics"| Exit["check exit code (0 / 1)"]
    MinCov --> Exit
```

- **Package boundaries (`depguard`)**:
  - `complexity.MatchPattern` is exported so `internal/cli` reuses the exact `**` glob matcher without duplicating logic or introducing cycles.
  - `AnalyzeTestAssertions` lives in `internal/complexity` (stdlib `go/ast`, `go/parser`, `io/fs` only) and ignores `**/*_test.go` while honoring `tests.no_assertions.exclude` and other configured excludes.
- **JSON Schema v1 compatibility**:
  - `entries[*].threshold` and `entries[*].severity`, `summary.warnings`, `summary.total_coverage`, and `summary.min_total_coverage` are optional (`omitempty`) so existing golden fixtures (`expected.json`) remain unchanged.
  - `tests.no_assertions` emits deterministic diagnostics to `stderr`, keeping `--format json` `stdout` valid.
- **Independence**:
  - `coverage.min_total` (#32) measures overall statement coverage and is independent of `--baseline` (#25).

## 3. Child Tasks & Roadmap Order

| Task | Title | Execution Order | Priority |
| :--- | :--- | :--- | :--- |
| `#32` | Fail when total coverage is below a configured minimum | `3` | `P1 - High` |
| `#31` | Per-path CRAP thresholds and warning severity | `4` | `P2 - Medium` |
| `#30` | Detect tests without assertions | `6` | `P2 - Medium` |
