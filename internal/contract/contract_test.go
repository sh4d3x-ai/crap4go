package contract_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/sh4d3x-ai/crap4go/internal/cli"
)

func TestGoldenHelp(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := cli.Run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run(--help) code = %d, stderr = %s", code, stderr.String())
	}
	golden, err := os.ReadFile("testdata/help.golden")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stdout.Bytes(), golden) {
		t.Fatalf("help differs from golden:\n got:\n%s\nwant:\n%s", stdout.String(), string(golden))
	}
}

func TestE2EModuleJSONFixture(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sourceFixture, err := filepath.Abs("../../testdata/e2e_module")
	if err != nil {
		t.Fatal(err)
	}
	fixture := t.TempDir()
	if err := os.CopyFS(fixture, os.DirFS(sourceFixture)); err != nil {
		t.Fatal(err)
	}
	sourceTime := time.Unix(1_700_000_000, 0)
	profileTime := sourceTime.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(fixture, "coverage.out"), profileTime, profileTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(fixture, "basic.go"), sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(fixture); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	var stdout, stderr bytes.Buffer
	code := cli.Run([]string{"check", "--format", "json", "--coverprofile", "coverage.out"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("e2e Run() code = %d, stderr = %s", code, stderr.String())
	}
	expected, err := os.ReadFile("expected.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stdout.Bytes(), expected) {
		t.Fatalf("e2e JSON differs:\n got:\n%s\nwant:\n%s", stdout.String(), string(expected))
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stale warning: %q", stderr.String())
	}
}

func TestSameLineFunctionsJSONFixture(t *testing.T) {
	copySameLineFixture(t)

	var stdout, stderr bytes.Buffer
	code := cli.Run([]string{"check", "--format", "json", "--coverprofile", "coverage.out"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("same-line Run() code = %d, stderr = %s", code, stderr.String())
	}
	expected, err := os.ReadFile("expected.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stdout.Bytes(), expected) {
		t.Fatalf("same-line JSON differs:\n got:\n%s\nwant:\n%s", stdout.String(), string(expected))
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stale warning: %q", stderr.String())
	}

	var document struct {
		Entries []struct {
			ID       string  `json:"id"`
			Coverage float64 `json:"coverage"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	coverages := make(map[string]float64)
	for _, entry := range document.Entries {
		coverages[entry.ID] = entry.Coverage
	}
	if coverages["example.com/same_line.A"] != 1 {
		t.Fatalf("A coverage = %v, want 1", coverages["example.com/same_line.A"])
	}
	if coverages["example.com/same_line.B"] != 0 {
		t.Fatalf("B coverage = %v, want 0", coverages["example.com/same_line.B"])
	}
}

func copySameLineFixture(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sourceFixture, err := filepath.Abs("../../testdata/same_line")
	if err != nil {
		t.Fatal(err)
	}
	fixture := t.TempDir()
	if err := os.CopyFS(fixture, os.DirFS(sourceFixture)); err != nil {
		t.Fatal(err)
	}
	// The source is a .gotmpl because gofmt would split the two functions onto separate lines.
	if err := os.Rename(filepath.Join(fixture, "basic.go.gotmpl"), filepath.Join(fixture, "basic.go")); err != nil {
		t.Fatal(err)
	}
	sourceTime := time.Unix(1_700_000_000, 0)
	profileTime := sourceTime.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(fixture, "basic.go"), sourceTime, sourceTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(fixture, "coverage.out"), profileTime, profileTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(fixture); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func readWorkflow(name string) ([]byte, error) {
	switch name {
	case "ci.yml":
		return os.ReadFile("../../.github/workflows/ci.yml")
	case "release.yml":
		return os.ReadFile("../../.github/workflows/release.yml")
	case "nightly.yml":
		return os.ReadFile("../../.github/workflows/nightly.yml")
	default:
		return nil, fmt.Errorf("unknown workflow name %q", name)
	}
}

func TestReleaseSupplyChainWorkflow(t *testing.T) {
	t.Parallel()
	fullSHAPattern := regexp.MustCompile(`@[0-9a-f]{40}(?:\s+#.*)?$`)

	for _, name := range []string{"ci.yml", "release.yml", "nightly.yml"} {
		data, err := readWorkflow(name)
		if err != nil {
			t.Fatalf("read workflow %s: %v", name, err)
		}
		for lineNumber, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "uses:") {
				continue
			}
			ref := strings.TrimSpace(strings.TrimPrefix(trimmed, "uses:"))
			if !fullSHAPattern.MatchString(ref) {
				t.Errorf("%s:%d action is not pinned to a full commit SHA: %q", name, lineNumber+1, ref)
			}
		}
	}

	releaseData, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	releaseText := string(releaseData)
	if !strings.Contains(releaseText, "version: 'v2.20.6'") {
		t.Error("release workflow must pin GoReleaser to exact version v2.20.6")
	}
	ciData, err := os.ReadFile("../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ciData), "version: 'v2.20.6'") {
		t.Error("CI workflow must pin GoReleaser to exact version v2.20.6")
	}
	if !strings.Contains(releaseText, "actions/attest-build-provenance@") {
		t.Error("release workflow missing build provenance attestation")
	}
	if !strings.Contains(releaseText, "if: ${{ !github.event.repository.private }}\n        uses: actions/attest-build-provenance@") {
		t.Error("attestation must be skipped for private repositories, which do not support it")
	}
	if !strings.Contains(releaseText, "subject-path:") || !strings.Contains(releaseText, "dist/checksums.txt") {
		t.Error("release provenance does not cover release artifacts and checksums")
	}
	if !strings.Contains(releaseText, "id-token: write") {
		t.Error("release job missing id-token permission for provenance")
	}

	assertNightlyWorkflow(t)
}

func TestAssertNightlyWorkflowRejectsWrongConditions(t *testing.T) {
	data := []byte(`jobs:
  fuzz:
    steps:
      - name: Fuzz FuzzConfig
        id: fuzz_config
        if: ${{ failure() }}
      - name: Fuzz FuzzCoverageParser
        id: fuzz_coverage
        if: ${{ failure() }}
      - name: Upload fuzz crash corpora
        if: ${{ always() }}
        with:
          if-no-files-found: ignore
`)
	if errors := validateNightlyWorkflow(data); len(errors) == 0 {
		t.Fatal("wrong nightly workflow conditions were accepted")
	}
}

func validateNightlyWorkflow(data []byte) []string {
	var nightly map[string]any
	if err := yaml.Unmarshal(data, &nightly); err != nil {
		return []string{"nightly workflow must be valid YAML"}
	}
	jobs, _ := nightly["jobs"].(map[string]any)
	fuzz, _ := jobs["fuzz"].(map[string]any)
	steps, _ := fuzz["steps"].([]any)
	errors := make([]string, 0)
	seen := make(map[string]bool)
	for _, raw := range steps {
		step, _ := raw.(map[string]any)
		id, _ := step["id"].(string)
		if id == "fuzz_config" || id == "fuzz_coverage" {
			seen[id] = true
			if step["if"] != "${{ always() }}" {
				errors = append(errors, id+" must use if: always()")
			}
		}
		name, _ := step["name"].(string)
		if name == "Upload fuzz crash corpora" {
			if step["if"] != "${{ failure() }}" {
				errors = append(errors, "upload step must use if: failure()")
			}
			with, _ := step["with"].(map[string]any)
			if with["if-no-files-found"] != "warn" {
				errors = append(errors, "upload step must set if-no-files-found: warn")
			}
		}
	}
	for _, id := range []string{"fuzz_config", "fuzz_coverage"} {
		if !seen[id] {
			errors = append(errors, id+" step missing")
		}
	}
	return errors
}

func assertNightlyWorkflow(t *testing.T) {
	t.Helper()

	nightlyData, err := readWorkflow("nightly.yml")
	if err != nil {
		t.Fatalf("read nightly workflow: %v", err)
	}
	nightlyText := string(nightlyData)
	for _, marker := range []string{
		"cron: '0 3 * * 1'",
		"workflow_dispatch:",
		"permissions:",
		"contents: read",
		"continue-on-error: true",
		"github.com/go-gremlins/gremlins/cmd/gremlins@v0.10.1",
		"go test -run=^$ -fuzz=^FuzzComplexity$ -fuzztime=60s ./internal/complexity",
		"go test -run=^$ -fuzz=^FuzzConfig$ -fuzztime=60s ./internal/config",
		"go test -run=^$ -fuzz=^FuzzCoverageParser$ -fuzztime=60s ./internal/coverage",
		`timeout 18m "$(go env GOPATH)/bin/gremlins" unleash ./internal/score ./internal/complexity ./internal/coverage ./internal/config`,
		"GITHUB_STEP_SUMMARY",
		// RED: crash-corpus upload contract.
		"if: ${{ failure() }}",
		"internal/complexity/testdata/fuzz",
		"internal/config/testdata/fuzz",
		"internal/coverage/testdata/fuzz",
		"if-no-files-found: warn",
		"actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02",
		"name: fuzz-crash-corpora",
		// RED: per-target outcomes must survive earlier target failures.
		"id: fuzz_complexity",
		"id: fuzz_config",
		"id: fuzz_coverage",
		"steps.fuzz_complexity.outcome",
		"steps.fuzz_config.outcome",
		"steps.fuzz_coverage.outcome",
	} {
		if !strings.Contains(nightlyText, marker) {
			t.Errorf("nightly workflow missing marker %q", marker)
		}
	}
	if strings.Contains(nightlyText, "if-no-files-found: ignore") {
		t.Error("nightly workflow must not hide missing fuzz corpora with if-no-files-found: ignore")
	}

	var nightly map[string]any
	if err := yaml.Unmarshal(nightlyData, &nightly); err != nil {
		t.Fatalf("parse nightly workflow: %v", err)
	}
	permissions, ok := nightly["permissions"].(map[string]any)
	if !ok || permissions["contents"] != "read" {
		t.Error("nightly workflow permissions.contents must be read")
	}
	jobs, ok := nightly["jobs"].(map[string]any)
	if !ok {
		t.Fatal("nightly workflow missing jobs map")
	}
	for _, message := range validateNightlyWorkflow(nightlyData) {
		t.Error(message)
	}
	for _, jobSpec := range []struct {
		name    string
		timeout int
	}{
		{name: "fuzz", timeout: 15},
		{name: "mutation", timeout: 20},
	} {
		jobName := jobSpec.name
		job, ok := jobs[jobName].(map[string]any)
		if !ok {
			t.Errorf("nightly workflow missing %s job", jobName)
			continue
		}
		if job["continue-on-error"] != true {
			t.Errorf("nightly %s job must set continue-on-error: true", jobName)
		}
		if job["timeout-minutes"] != jobSpec.timeout {
			t.Errorf("nightly %s job timeout-minutes = %v, want %d", jobName, job["timeout-minutes"], jobSpec.timeout)
		}
	}
}

func TestReadWorkflowUnknownName(t *testing.T) {
	t.Parallel()

	_, err := readWorkflow("unknown.yml")
	if err == nil {
		t.Fatal("readWorkflow() error = nil, want unknown workflow error")
	}
}

func TestContractStructure(t *testing.T) {
	t.Parallel()

	contract, err := os.ReadFile("../../docs/contracts/cli.md")
	if err != nil {
		t.Fatalf("read CLI contract: %v", err)
	}

	text := string(contract)
	required := []string{
		"## 1. Commands",
		"coverage profile",
		"older than analyzed source",
		"re-run tests to refresh",
		"`crap4go analyze [flags] [patterns...]`",
		"`crap4go check [flags]`",
		"`crap4go init [--force]`",
		"`crap4go version` / `--version`",
		"## 2. Flags (`analyze` and `check`)",
		"Flags may appear before or after positional",
		"`--` ends flag parsing",
		"--config",
		"--threshold",
		"--coverprofile",
		"--run-tests",
		"--changed",
		"--diff",
		"--diff-base",
		"--format",
		"--top",
		"--baseline",
		"--write-baseline",
		"`--diff` compares the working tree against `HEAD`",
		"`--diff-base <ref>` compares the working tree against `git merge-base <ref> HEAD`",
		"untracked, non-ignored `.go` files",
		"deletion-only hunks",
		"Positional patterns",
		"`**` matches zero or more",
		"Subdirectories below the module root",
		"`.` and `./` select the whole module",
		"Matching zero analyzable `.go` files",
		"malformed source or exclude pattern",
		"accept `/` or `\\`",
		"empty `--changed`/`--diff*`",
		"## 3. Config File (`crap4go.yaml`)",
		"sources:",
		"coverage:",
		"coverage.min_total",
		"baseline:",
		"baseline.file",
		"[baselined]",
		"baselined_violations",
		`"baselined"`,
		"crap.severity",
		"crap.overrides",
		"[warn]",
		`"warnings"`,
		`"threshold": { "type": "number", "minimum": 0 }`,
		`"severity": { "enum": ["error", "warning"] }`,
		"total_coverage",
		"min_total_coverage",
		"## 4. Output Formats",
		"### GitHub Actions (`--format github`)",
		"::error file=<escapedFile>,line=<line>,title=CRAP violation::<escapedID>",
		"::warning file=<escapedFile>,line=<line>,title=CRAP warning::<escapedID>",
		"Property values escape",
		"Default console and JSON output",
		"uncovered-unknown: <id> · <file>:<line>",
		`"uncovered_unknown"`,
		`"required": ["id", "file", "line"]`,
		`"additionalProperties": false`,
		"### JSON Schema v1",
		`"schema": 1`,
		`"summary": {`,
		`"entries": [`,
		"## 5. Exit Codes",
		"| `0` |",
		"| `1` |",
		"| `2` |",
		"| `3` |",
	}

	for _, marker := range required {
		if !strings.Contains(text, marker) {
			t.Errorf("CLI contract missing marker %q", marker)
		}
	}

	for _, path := range []string{"../../go.mod", "../../Makefile", "../../.golangci.yml", "../../crap4go.yaml"} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("required scaffold file %s missing: %v", path, err)
		}
	}

	schema, example := extractContractJSONBlocks(t, text)
	assertJSONTopLevelKeys(t, "JSON Schema v1", schema, "$schema", "$id", "properties")
	assertJSONTopLevelKeys(t, "example JSON report", example, "schema", "summary", "entries")
	assertJSONSchemaUncoveredUnknown(t, schema)
	assertYAMLConfig(t)
}

func assertJSONSchemaUncoveredUnknown(t *testing.T, schema json.RawMessage) {
	t.Helper()

	var document map[string]json.RawMessage
	if err := json.Unmarshal(schema, &document); err != nil {
		t.Fatalf("JSON Schema v1 is invalid: %v", err)
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(document["properties"], &properties); err != nil {
		t.Fatalf("JSON Schema v1 properties is invalid: %v", err)
	}
	raw, ok := properties["uncovered_unknown"]
	if !ok {
		t.Fatal("JSON Schema v1 missing properties.uncovered_unknown")
	}
	var unknown map[string]json.RawMessage
	if err := json.Unmarshal(raw, &unknown); err != nil {
		t.Fatalf("properties.uncovered_unknown is invalid: %v", err)
	}
	if string(unknown["type"]) != `"array"` {
		t.Errorf("uncovered_unknown.type = %s, want \"array\"", unknown["type"])
	}
	var item map[string]json.RawMessage
	if err := json.Unmarshal(unknown["items"], &item); err != nil {
		t.Fatalf("uncovered_unknown.items is invalid: %v", err)
	}
	var itemProperties map[string]json.RawMessage
	if err := json.Unmarshal(item["properties"], &itemProperties); err != nil {
		t.Fatalf("uncovered_unknown.items.properties is invalid: %v", err)
	}
	for _, key := range []string{"id", "file", "line"} {
		if _, ok := itemProperties[key]; !ok {
			t.Errorf("uncovered_unknown.items.properties missing %q", key)
		}
	}
}

func assertThresholdRatchet(t *testing.T, config map[string]any) {
	t.Helper()
	crapConfig, ok := config["crap"].(map[string]any)
	if !ok {
		t.Errorf("crap4go.yaml crap has type %T, want map", config["crap"])
		return
	}
	crapThreshold, ok := crapConfig["threshold"].(int)
	if !ok {
		t.Errorf("crap4go.yaml crap.threshold has type %T, want integer", crapConfig["threshold"])
	} else if crapThreshold > 16 {
		t.Errorf("crap4go.yaml crap.threshold = %d, want <= 16", crapThreshold)
	}
}

func assertYAMLConfig(t *testing.T) {
	t.Helper()

	yamlData, err := os.ReadFile("../../crap4go.yaml")
	if err != nil {
		t.Fatalf("read crap4go.yaml: %v", err)
	}

	var config map[string]any
	if err := yaml.Unmarshal(yamlData, &config); err != nil {
		t.Fatalf("parse crap4go.yaml: %v", err)
	}

	for _, key := range []string{"version", "crap", "sources", "coverage"} {
		if _, ok := config[key]; !ok {
			t.Errorf("crap4go.yaml missing top-level key %q", key)
		}
	}
	if got := config["version"]; got != 1 {
		t.Errorf("crap4go.yaml version = %v, want 1", got)
	}
	assertThresholdRatchet(t, config)

	sources, ok := config["sources"].([]any)
	if !ok {
		t.Errorf("crap4go.yaml sources has type %T, want []any", config["sources"])
	} else if len(sources) != 1 || sources[0] != "./..." {
		t.Errorf("crap4go.yaml sources = %v, want [./...]", sources)
	}

	coverage, ok := config["coverage"].(map[string]any)
	if !ok {
		t.Errorf("crap4go.yaml coverage has type %T, want map[string]any", config["coverage"])
		return
	}
	assertCoverageContract(t, coverage)
}

func assertCoverageContract(t *testing.T, coverage map[string]any) {
	t.Helper()
	if got := coverage["profile"]; got != "coverage.out" {
		t.Errorf("crap4go.yaml coverage.profile = %v, want coverage.out", got)
	}
	if got := coverage["run_tests"]; got != false {
		t.Errorf("crap4go.yaml coverage.run_tests = %v, want false", got)
	}
	if got := coverage["required"]; got != true {
		t.Errorf("crap4go.yaml coverage.required = %v, want true", got)
	}
	if got := coverage["missing"]; got != "zero" {
		t.Errorf("crap4go.yaml coverage.missing = %v, want zero", got)
	}
}

func extractContractJSONBlocks(t *testing.T, text string) (json.RawMessage, json.RawMessage) {
	t.Helper()

	const fence = "```json"
	var blocks []json.RawMessage
	remaining := text
	for {
		start := strings.Index(remaining, fence)
		if start == -1 {
			break
		}
		remaining = remaining[start+len(fence):]
		end := strings.Index(remaining, "```")
		if end == -1 {
			t.Fatal("CLI contract has an unterminated fenced JSON block")
		}

		raw := json.RawMessage(strings.TrimSpace(remaining[:end]))
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatalf("invalid fenced JSON block: %v", err)
		}
		blocks = append(blocks, raw)
		remaining = remaining[end+3:]
	}

	if len(blocks) != 2 {
		t.Fatalf("CLI contract has %d fenced JSON blocks, want 2", len(blocks))
	}

	var schema, example json.RawMessage
	for _, block := range blocks {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(block, &object); err != nil {
			t.Fatalf("invalid fenced JSON block: %v", err)
		}
		if _, ok := object["$schema"]; ok {
			schema = block
		}
		if _, ok := object["schema"]; ok {
			example = block
		}
	}
	if len(schema) == 0 {
		t.Fatal("CLI contract missing JSON Schema v1 fenced block")
	}
	if len(example) == 0 {
		t.Fatal("CLI contract missing example JSON report fenced block")
	}
	return schema, example
}

func assertJSONTopLevelKeys(t *testing.T, name string, raw json.RawMessage, keys ...string) {
	t.Helper()

	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatalf("%s is invalid JSON: %v", name, err)
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Errorf("%s missing top-level key %q", name, key)
		}
	}
}
