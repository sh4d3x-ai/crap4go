# Feature ADR #22: Adoption and Quality Signals for crap4go

Parent Feature: [#22](https://github.com/sh4d3x-ai/crap4go/issues/22)

## 1. Overview

Lower adoption friction on existing Go codebases and improve CI visibility and CLI ergonomics across four tasks:
- **#35**: Read each source file at most once per run and accept flags after positional patterns (`--` ends flag parsing).
- **#26**: Emit deterministic GitHub Actions workflow annotations (`::error` / `::warning`) via `--format github`.
- **#25**: Add baseline mode (`--baseline`, `--write-baseline`, `baseline.file`) using deterministic JSON (`schema: 1`) keyed by `Unit.ID` and `round2(CRAP)` comparison.
- **#27**: Add a non-blocking weekly + manual `.github/workflows/nightly.yml` running `testing.F` fuzz targets and `gremlins` mutation testing with SHA-pinned actions.
- **#24**: Measure and optionally gate statement coverage of lines changed by `--diff` / `--diff-base` via `coverage.ChangedLineCoverage` and `coverage.min_changed`.
- **#33**: Pilot `crap4go` on a real Go project (`sh4d3x-ai/charles-mcp`) and record findings.

## 2. Contract & Architecture Decisions

> Note: `crap4go` is a stateless stdlib-only Go CLI (`ADR-001`); there is no SQLite database. Contracts are defined via Go domain structs, `crap4go.yaml`, and JSON Schema v1.

### Data Model (`erDiagram`)
```mermaid
erDiagram
    Config ||--o{ Unit : "filters via sources/exclude"
    Config ||--o| Baseline : "loads baseline.file"
    GitDiffScope ||--o{ Unit : "scopes via --changed/--diff*"
    GitDiffScope ||--o{ Block : "intersects ChangedLines"
    Unit ||--o{ Block : "attributed by file + range"
    Unit ||--|| Score : "evaluated with CRAP"
    Baseline ||--o{ Score : "marks baselined by Unit.ID"
    Report ||--|{ Score : "sorted deterministically"

    Config {
        stringList sources
        float64 threshold
        float64 min_total
        float64 min_changed
        string baseline_file
    }
    GitDiffScope {
        string file
        int start_line
        int end_line
    }
    Unit {
        string id
        string file
        int line
        int complexity
    }
    Block {
        string file
        int start_line
        int end_line
        int num_stmts
        int count
    }
    Score {
        string id
        float64 crap
        bool violation
        bool baselined
    }
    Report {
        int schema
        int violations
        float64 total_coverage
        float64 changed_coverage
    }
```

### Execution Flow (`sequenceDiagram`)
```mermaid
sequenceDiagram
    participant U as User/CI
    participant CLI as cli.Run
    participant CFG as config.Load
    participant GIT as gitscope
    participant AST as complexity.Analyze
    participant COV as coverage
    participant SCR as score.Evaluate
    participant BASE as baseline
    participant RPT as report.Write

    U->>CLI: crap4go analyze/check [flags] [patterns]
    CLI->>CFG: reorderArgs + Load(crap4go.yaml)
    alt invalid flag or config
        CFG-->>CLI: err (exit 2)
    end
    CLI->>AST: Analyze(fsys, single-read)
    alt --changed / --diff / --diff-base
        CLI->>GIT: ChangedFiles / ChangedLines
        alt outside git repo
            GIT-->>CLI: err (exit 2)
        end
    end
    CLI->>COV: ParseProfile + TotalStatementCoverage + ChangedLineCoverage
    alt missing required profile
        COV-->>CLI: err (exit 3)
    end
    CLI->>SCR: Evaluate(units, stats, threshold)
    opt --baseline / --write-baseline
        CLI->>BASE: Load / Write / Apply
    end
    CLI->>RPT: Write(console | json | github)
    alt CRAP violation or coverage < min_total/min_changed
        CLI-->>U: exit 1
    else clean
        CLI-->>U: exit 0
    end
```

### Task Dependency & Execution Graph (`flowchart LR`)
```mermaid
flowchart LR
    F22["#22 Feature: Adoption & Quality Signals"]
    T35["#35 Single-read & trailing flags (Done)"]
    T26["#26 --format github (Done)"]
    T25["#25 Baseline mode (Done)"]
    T27["#27 Nightly fuzz & gremlins (Done)"]
    T24["#24 Changed-line coverage gate (Todo)"]
    T33["#33 Real-project pilot (charles-mcp)"]

    F22 --> T35
    F22 --> T26
    F22 --> T25
    F22 --> T27
    F22 --> T24
    T24 --> T33
```

- **Package boundaries (`depguard`)**:
  - `internal/baseline` is a new stdlib-only package importing only `internal/score`; `internal/cli` is allowed to import `internal/baseline`.
  - `internal/coverage` remains stdlib-only and never imports `internal/gitscope` (receives `map[string][]coverage.LineRange` converted in `internal/cli`).
  - `internal/score` remains I/O-free (`Baselined bool`, `BaselinedViolations int`, `ChangedCoverage *float64`, `MinChangedCoverage *float64`).
- **JSON Schema v1 compatibility**:
  - `--format github` leaves default `console` and `json` outputs unchanged.
  - Baseline adds optional `baselined` (`entries[*]`) and `baselined_violations` (`summary`).
  - Changed-line coverage adds optional `changed_coverage` and `min_changed_coverage` (`summary`, `omitempty`).
- **Report counting**:
  - `internal/report.countViolations` and `consoleEntries` exclude `Baselined: true` entries from active violations; baselined entries render in the non-violating tail with `[baselined]`.

## 3. Child Tasks & Roadmap Order

| Task | Title | Execution Order | Priority |
| :--- | :--- | :--- | :--- |
| `#35` | Read each source once and handle flags after positional patterns | `1` | `P1 - High` |
| `#26` | Annotate violations in pull request diffs (`--format github`) | `2` | `P1 - High` |
| `#25` | Baseline mode for adopting crap4go on existing code | `5` | `P2 - Medium` |
| `#27` | Run fuzz and mutation testing on a schedule | `7` | `P3 - Low` |
| `#24` | Report and gate coverage of changed lines | `8` | `P1 - High` |
| `#33` | Try crap4go on a real Go project and record findings | `9` | `P2 - Medium` |
