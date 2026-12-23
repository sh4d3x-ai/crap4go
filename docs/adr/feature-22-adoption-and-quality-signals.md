# Feature ADR #22: Adoption and Quality Signals for crap4go

Parent Feature: [#22](https://github.com/sh4d3x-ai/crap4go/issues/22)

## 1. Overview

Lower adoption friction on existing Go codebases and improve CI visibility and CLI ergonomics across four tasks:
- **#35**: Read each source file at most once per run and accept flags after positional patterns (`--` ends flag parsing).
- **#26**: Emit deterministic GitHub Actions workflow annotations (`::error` / `::warning`) via `--format github`.
- **#25**: Add baseline mode (`--baseline`, `--write-baseline`, `baseline.file`) using deterministic JSON (`schema: 1`) keyed by `Unit.ID` and `round2(CRAP)` comparison.
- **#27**: Add a non-blocking weekly + manual `.github/workflows/nightly.yml` running `testing.F` fuzz targets and `gremlins` mutation testing with SHA-pinned actions.

## 2. Contract & Architecture Decisions

```mermaid
flowchart LR
    Args["CLI args (flags before/after patterns)"] -->|"reorderArgs (stop at --)"| Flags["cliOptions + patterns"]
    Flags -->|"single ReadFile per source"| AST["complexity.Analyze"]
    AST --> Score["score.Evaluate"]
    Score -->|"--baseline / --write-baseline"| Base["internal/baseline (Unit.ID + round2 CRAP)"]
    Base -->|"--format console|json|github"| Report["internal/report"]
```

- **Package boundaries (`depguard`)**:
  - `internal/baseline` is a new stdlib-only package importing only `internal/score`; `internal/cli` is allowed to import `internal/baseline`.
  - `internal/score` remains I/O-free (`Baselined bool`, `BaselinedViolations int`).
- **JSON Schema v1 compatibility**:
  - `--format github` leaves default `console` and `json` outputs unchanged.
  - Baseline adds optional `baselined` (`entries[*]`) and `baselined_violations` (`summary`).
- **Report counting**:
  - `internal/report.countViolations` and `consoleEntries` exclude `Baselined: true` entries from active violations; baselined entries render in the non-violating tail with `[baselined]`.

## 3. Child Tasks & Roadmap Order

| Task | Title | Execution Order | Priority |
| :--- | :--- | :--- | :--- |
| `#35` | Read each source once and handle flags after positional patterns | `1` | `P1 - High` |
| `#26` | Annotate violations in pull request diffs (`--format github`) | `2` | `P1 - High` |
| `#25` | Baseline mode for adopting crap4go on existing code | `5` | `P2 - Medium` |
| `#27` | Run fuzz and mutation testing on a schedule | `7` | `P3 - Low` |
