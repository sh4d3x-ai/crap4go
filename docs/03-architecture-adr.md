# Architecture Decision Records (Core) — crap4go

Cross-feature architectural decisions and the Feature ADR Index. Feature-specific designs live in `docs/adr/feature-<id>-<slug>.md`.

## 1. Context & Design Principles

`crap4go` is a clean-room Go CLI quality gate that computes per-function CRAP scores (`comp^2 * (1 - cov)^3 + comp`) and enforces configurable thresholds. Design aligns with:
- Effective Go, Go Code Review Comments, Google Go Style Guide, and Uber Go Style Guide.
- Deterministic, read-only analysis (`AGENTS.md` P3, P5) with zero `cgo` and minimal dependencies.

## 2. Core ADRs

### ADR-001: Stdlib-First Clean-Room Package Layout & Dependency Boundaries
- **Status**: Accepted
- **Decision**:
  - Use the standard Go layout: `cmd/crap4go/` (entrypoint only) and `internal/{complexity,coverage,score,report,config,gitscope,cli,contract}/`.
  - Rely on the Go standard library (`go/ast`, `go/parser`, `go/token`, `flag`, `encoding/json`, `io/fs`) plus a single YAML library (`gopkg.in/yaml.v3`). Any additional dependency requires a dedicated ADR.
  - Enforce acyclic, one-way dependencies via `golangci-lint` `depguard`:
    - `cmd/crap4go` → `internal/cli`
    - `internal/cli` → `{config, gitscope, complexity, coverage, score, report}`
    - `internal/score` → plain structs only (no I/O, no `os`/`fs`)
    - `internal/complexity` and `internal/coverage` never import each other.
  - Abstract filesystem reads via `fs.FS` (`fstest.MapFS` in tests) and external processes (`git`, `go test`) behind narrow consumer-side interfaces.

### ADR-002: Go Quality Gate, Security & Static Analysis Standards
- **Status**: Accepted
- **Decision**:
  - `make check` is the mandatory local and CI quality gate (`ubuntu-latest`, `macos-latest`, `windows-latest`), comprising:
    1. **Formatting**: `gofmt -l .` (empty) and `goimports` grouping.
    2. **Static Analysis**: `go vet ./...` + `golangci-lint run` with `gocyclo`, `gocognit`, `dupl`, `funlen`, `errcheck`, `staticcheck`, `revive`, `gosec`, `depguard`, `errorlint` (enforcing `%w` and `errors.Is`/`As`), `exhaustive` (complete enum switches for exit codes, output formats, missing-coverage policies), `copyloopvar`, and `intrange`.
    3. **Supply Chain & Vulnerability Scanning**: `govulncheck ./...` (call-graph-aware vulnerability scan) + Dependabot + reproducible `-trimpath` builds with checksums and SBOM via `goreleaser`.
    4. **Testing**: `go test -race -coverprofile=coverage.out ./...`, `testing.F` fuzz targets on untrusted-input parsers (`complexity`, `coverage`, `config`) to guarantee panic-free handling, and `testing.B` benchmarks guarding the `100k LOC < 2s` SLA.
    5. **Self-Check & Contract**: `crap4go check --coverprofile coverage.out` on its own codebase, plus golden contract tests in `internal/contract/` synced with `docs/contracts/cli.md`.

### ADR-003: Metric & Output Determinism
- **Status**: Accepted
- **Decision**:
  - Complexity follows `gocyclo`-compatible counting (`ai/context/crap-01-metrics.md` §3).
  - Coverage maps Go `-coverprofile` (`set|count|atomic`) blocks by module-relative path and innermost unit range, matching `go tool cover -func`.
  - Output is byte-identical across runs: sorted by `CRAP desc → file → line → id`, no wall-clock timestamps, hostnames, or absolute paths; `--format json` writes only JSON to `stdout` and diagnostics to `stderr`.

## 7. Feature ADR Index

| Feature ID | Title | ADR File | Status |
| :--- | :--- | :--- | :--- |
| `#1` | `[MVP] CRAP Metric CLI Quality Gate for Go` | `docs/adr/feature-1-crap4go-mvp.md` | Accepted |
| `#22` | `[Feature] Adoption and quality signals for crap4go` | `docs/adr/feature-22-adoption-and-quality-signals.md` | Accepted |
| `#29` | `[Feature] Stronger checks against weak tests and uneven code` | `docs/adr/feature-29-stronger-test-checks.md` | Accepted |
