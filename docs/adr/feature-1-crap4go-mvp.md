# Feature ADR #1: CRAP Metric CLI Quality Gate for Go (MVP)

Parent Feature: [#1](https://github.com/sh4d3x-ai/crap4go/issues/1)

## 1. Overview

Deliver the MVP `crap4go` CLI (`analyze`, `check`, `init`, `version`) as a clean-room Go binary that parses Go ASTs, maps `-coverprofile` statement coverage onto function units, computes deterministic CRAP scores, and enforces quality thresholds in local runs and CI.

## 2. Contract Diagrams

### Data Model (`erDiagram`)
```mermaid
erDiagram
    Config ||--o{ Unit : "filters via sources/exclude"
    Unit ||--o{ Block : "attributed by file + line range"
    Profile ||--|{ Block : "parsed from -coverprofile"
    Unit ||--|| Score : "scored with CRAP formula"
    Report ||--|{ Score : "sorted deterministically"

    Config {
        stringList sources
        stringList exclude
        float64 threshold
        string profile
        bool run_tests
        bool required
        string missing
    }
    Unit {
        string id
        string file
        int line
        int end_line
        int complexity
    }
    Block {
        string file
        int start_line
        int start_col
        int end_line
        int end_col
        int num_stmts
        int count
    }
    Score {
        string id
        string file
        int line
        int complexity
        float64 coverage
        float64 crap
        bool violation
    }
    Report {
        int schema
        float64 threshold
        int functions
        int violations
        float64 max_crap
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
    participant COV as coverage.Load
    participant SCR as score.Evaluate
    participant RPT as report.Write

    U->>CLI: crap4go analyze/check [flags] [patterns]
    CLI->>CFG: Load(crap4go.yaml, flags)
    alt invalid flag/config
        CFG-->>CLI: err (exit 2)
    end
    opt --changed or --diff*
        CLI->>GIT: ChangedFiles / ChangedLines(ref)
        alt outside git repo
            GIT-->>CLI: err (exit 2)
        end
    end
    opt --run-tests
        CLI->>CLI: exec go test -coverprofile=tmp
        alt go test failed
            CLI-->>U: stderr + exit 3
        end
    end
    CLI->>AST: Analyze(fs, patterns, exclude)
    CLI->>COV: ParseProfile(profilePath, modulePath)
    alt required profile missing or parse error
        COV-->>CLI: err (exit 3)
    end
    CLI->>SCR: Evaluate(units, blocks, threshold, missingPolicy)
    CLI->>RPT: Write(stdout, format, topN)
    alt any violation
        CLI-->>U: exit 1
    else clean
        CLI-->>U: exit 0
    end
```

### Task Dependency & Execution Graph (`flowchart LR`)
```mermaid
flowchart LR
    T2["#2 Bootstrap & CLI Contract"] --> T3["#3 internal/complexity"]
    T2 --> T4["#4 internal/coverage"]
    T3 --> T5["#5 score & report"]
    T4 --> T5
    T5 --> T6["#6 config, gitscope & CLI"]
    T6 --> T7["#7 CI & GoReleaser"]
```

## 3. Package Interfaces (Stubs)

- `internal/complexity`:
  - `type Unit struct { ID, File string; Line, EndLine, Complexity int }`
  - `func Analyze(fsys fs.FS, modulePath string, opts Options) ([]Unit, error)`
- `internal/coverage`:
  - `type Block struct { File string; StartLine, StartCol, EndLine, EndCol, NumStmts, Count int }`
  - `func ParseProfile(r io.Reader, modulePath string) ([]Block, error)`
  - `func Attribute(units []UnitRange, blocks []Block) map[string]StatementStats`
- `internal/score`:
  - `type MissingPolicy string` (`"zero"`, `"skip"`)
  - `func Evaluate(units []UnitInput, stats map[string]StatementStats, threshold float64, policy MissingPolicy) Result`
- `internal/report`:
  - `type Format string` (`"console"`, `"json"`)
  - `func Write(w io.Writer, res score.Result, opts WriteOptions) error`
- `internal/config`:
  - `func Load(fsys fs.FS, path string, overrides FlagOverrides) (Config, error)`
- `internal/gitscope`:
  - `type Runner interface { Run(ctx context.Context, dir string, args ...string) ([]byte, error) }`
  - `func ChangedFiles(ctx context.Context, r Runner, dir string) (map[string]struct{}, error)`
  - `func ChangedLines(ctx context.Context, r Runner, dir, baseRef string) (map[string][]LineRange, error)`
- `internal/cli`:
  - `func Run(args []string, stdout, stderr io.Writer) int`

## 4. Metric & Fixture Decisions

- **Function literals**: closures inside a declaration roll up into the enclosing `ast.FuncDecl`; package-level `var x = func() { ... }` are separate `<file-level var name>` units (`testdata/complexity_basic/`).
- **Build tags**: all `.go` files parsed regardless of `//go:build`; OS twins are distinct `file:line` units.
- **Multi-module**: `go.work` out of scope for MVP; blocks outside `go.mod` module path are ignored (`testdata/coverage_basic/`).
- **Determinism**: sort by `CRAP desc -> File asc -> Line asc -> ID asc`; no timestamps or absolute paths (`testdata/e2e_module/`).

## 5. Sibling-Instance Registration Checklist

When adding a new CLI flag, config key, or output format:
1. Update `docs/contracts/cli.md`
2. Update `internal/config` struct + defaults + validation
3. Update `internal/cli` flag parsing + `--help` text
4. Update `internal/report` (if output-visible)
5. Regenerate and verify `internal/contract/` golden snapshots
