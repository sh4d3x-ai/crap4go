package config

import (
	"testing"
	"testing/fstest"
)

func TestLoadCoverageMinChangedValidation(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"-1", "101", ".nan", ".inf", "-.inf"} {
		t.Run("reject_"+value, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(
				"coverage:\n  min_changed: " + value + "\n",
			)}}
			if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
				t.Fatalf("Load() accepted coverage.min_changed %q", value)
			}
		})
	}

	for _, value := range []string{"", "0", "50", "100"} {
		t.Run("accept_"+value, func(t *testing.T) {
			yaml := "{}\n"
			if value != "" {
				yaml = "coverage:\n  min_changed: " + value + "\n"
			}
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(yaml)}}
			cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
			if err != nil {
				t.Fatalf("Load() rejected value %q: %v", value, err)
			}
			if value == "" {
				if cfg.Coverage.MinChanged != nil {
					t.Fatal("nil coverage.min_changed was not preserved")
				}
			} else if cfg.Coverage.MinChanged == nil {
				t.Fatalf("coverage.min_changed = nil for %q", value)
			}
		})
	}
}

func TestLoadNormalizesWhitespaceBaselineFile(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte("baseline:\n  file: \" \\t\\n \"\n")}}
	cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Baseline.File != "" {
		t.Fatalf("baseline.file = %q, want empty", cfg.Baseline.File)
	}
}

func TestLoadDefaultsAndPrecedence(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{}
	cfg, err := Load(fsys, "missing.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Threshold != 30 || cfg.Crap.Threshold != 30 {
		t.Fatalf("threshold = %v/%v, want 30/30", cfg.Threshold, cfg.Crap.Threshold)
	}
	if cfg.Coverage.Profile != "coverage.out" {
		t.Fatalf("profile = %q", cfg.Coverage.Profile)
	}

	threshold := 42.0
	cfg, err = Load(fsys, "missing.yaml", FlagOverrides{Threshold: &threshold})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Threshold != 42 || cfg.Crap.Threshold != 42 {
		t.Fatalf("override threshold = %v/%v", cfg.Threshold, cfg.Crap.Threshold)
	}
}

func TestLoadYAMLAndKnownFields(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(`
version: 1
threshold: 25
sources: ["./pkg/..."]
exclude: ["**/*_test.go"]
crap:
  enabled: true
  threshold: 25
coverage:
  profile: cover.out
  run_tests: true
  required: true
  missing: skip
baseline:
  file: custom-baseline.json
`)}}
	cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Coverage.Profile != "cover.out" || cfg.Coverage.Missing != MissingSkip {
		t.Fatalf("coverage = %#v", cfg.Coverage)
	}
	if cfg.Baseline.File != "custom-baseline.json" {
		t.Fatalf("baseline.file = %q, want custom-baseline.json", cfg.Baseline.File)
	}
	override := "override-baseline.json"
	cfg, err = Load(fsys, "crap4go.yaml", FlagOverrides{Baseline: &override})
	if err != nil {
		t.Fatalf("Load() baseline override error = %v", err)
	}
	if cfg.Baseline.File != override {
		t.Fatalf("baseline override = %q, want %q", cfg.Baseline.File, override)
	}

	fsys["bad.yaml"] = &fstest.MapFile{Data: []byte("unknown_key: true\n")}
	if _, err := Load(fsys, "bad.yaml", FlagOverrides{}); err == nil {
		t.Fatal("Load() unknown key error = nil")
	}
}

func TestLoadRejectsNaNAndInf(t *testing.T) {
	t.Parallel()
	for _, threshold := range []string{".nan", ".inf", "-.inf"} {
		t.Run(threshold, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte("threshold: " + threshold + "\n")}}
			if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
				t.Fatalf("Load() accepted threshold %q", threshold)
			}
		})
		t.Run("crap-"+threshold, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte("crap:\n  threshold: " + threshold + "\n")}}
			if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
				t.Fatalf("Load() accepted crap.threshold %q", threshold)
			}
		})
	}
}

func TestThresholdPrecedence(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte("threshold: 25\ncrap:\n  enabled: true\n")}}
	cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Crap.Threshold != 25 {
		t.Fatalf("crap.threshold = %v, want top-level threshold 25", cfg.Crap.Threshold)
	}

	fsys["crap4go.yaml"] = &fstest.MapFile{Data: []byte("threshold: 25\ncrap:\n  threshold: 40\n")}
	cfg, err = Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Crap.Threshold != 40 {
		t.Fatalf("crap.threshold = %v, want 40", cfg.Crap.Threshold)
	}
}

func TestLoadRejectsDashPrefixedSources(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(`sources: ["-exec=./pwn.sh"]
`)}}
	if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
		t.Fatal("Load() accepted a dash-prefixed source")
	}
}

func TestLoadCoverageMinTotalValidation(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{}
	cfg, err := Load(fsys, "missing.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() unset error = %v", err)
	}
	if cfg.Coverage.MinTotal != nil {
		t.Fatalf("Coverage.MinTotal = %v, want nil", cfg.Coverage.MinTotal)
	}

	for _, value := range []string{"0", "50", "100"} {
		t.Run("accept-"+value, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte("coverage:\n  min_total: " + value + "\n")}}
			cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
			if err != nil {
				t.Fatalf("Load() rejected %s: %v", value, err)
			}
			if cfg.Coverage.MinTotal == nil {
				t.Fatalf("Coverage.MinTotal = nil, want %s", value)
			}
		})
	}

	for _, value := range []string{"-0.1", "100.1", ".nan", ".inf", "-.inf"} {
		t.Run("reject-"+value, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte("coverage:\n  min_total: " + value + "\n")}}
			if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
				t.Fatalf("Load() accepted coverage.min_total %q", value)
			}
		})
	}

}

func TestLoadCrapOverridesValidation(t *testing.T) {
	t.Parallel()

	valid := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(`
crap:
  severity: warning
  overrides:
    - path: "internal/**"
      threshold: 50
      severity: warning
`)}}
	cfg, err := Load(valid, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() valid overrides error = %v", err)
	}
	if cfg.Crap.Severity != "warning" || len(cfg.Crap.Overrides) != 1 {
		t.Fatalf("crap config = %#v", cfg.Crap)
	}

	invalid := map[string]string{
		"empty path":                "crap:\n  overrides:\n    - path: \"\"\n",
		"invalid glob":              "crap:\n  overrides:\n    - path: \"[\"\n",
		"negative threshold":        "crap:\n  overrides:\n    - path: \"p/**\"\n      threshold: -1\n",
		"nan threshold":             "crap:\n  overrides:\n    - path: \"p/**\"\n      threshold: .nan\n",
		"invalid severity":          "crap:\n  severity: info\n",
		"override invalid severity": "crap:\n  overrides:\n    - path: \"p/**\"\n      severity: info\n",
	}
	for name, data := range invalid {
		t.Run(name, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(data)}}
			if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
				t.Fatalf("Load() accepted invalid config:\n%s", data)
			}
		})
	}
}

func TestLoadEmptySeverityDefaultsToError(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(`
crap:
  severity: ""
  overrides:
    - path: "internal/**"
      threshold: 50
      severity: ""
`)}}
	cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() empty severity error = %v", err)
	}
	if cfg.Crap.Severity != "error" {
		t.Errorf("crap.severity = %q, want error", cfg.Crap.Severity)
	}
	if len(cfg.Crap.Overrides) != 1 || cfg.Crap.Overrides[0].Severity != "error" {
		t.Errorf("override severity = %#v, want error", cfg.Crap.Overrides)
	}
}

func TestLoadTestsNoAssertionsValidation(t *testing.T) {
	t.Parallel()

	valid := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(`
tests:
  no_assertions:
    enabled: true
    severity: warning
    exclude:
      - "integration/**"
`)}}
	cfg, err := Load(valid, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() valid config error = %v", err)
	}
	if !cfg.Tests.NoAssertions.Enabled || cfg.Tests.NoAssertions.Severity != "warning" {
		t.Fatalf("tests config = %#v", cfg.Tests)
	}

	defaults, err := Load(fstest.MapFS{}, "missing.yaml", FlagOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Tests.NoAssertions.Enabled || defaults.Tests.NoAssertions.Severity != "warning" {
		t.Fatalf("default tests config = %#v", defaults.Tests)
	}

	invalid := map[string]string{
		"severity": "tests:\n  no_assertions:\n    severity: info\n",
		"glob":     "tests:\n  no_assertions:\n    exclude: [\"[\"]\n",
	}
	for name, data := range invalid {
		t.Run(name, func(t *testing.T) {
			fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(data)}}
			if _, err := Load(fsys, "crap4go.yaml", FlagOverrides{}); err == nil {
				t.Fatalf("Load() accepted invalid tests config:\n%s", data)
			}
		})
	}
}

func TestLoadExistingConfigUnchanged(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: []byte(`
crap:
  enabled: true
  threshold: 30
coverage:
  profile: coverage.out
`)}}
	cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Crap.Severity != "error" {
		t.Errorf("default severity = %q, want error", cfg.Crap.Severity)
	}
	if len(cfg.Crap.Overrides) != 0 {
		t.Errorf("default overrides = %#v, want empty", cfg.Crap.Overrides)
	}
}
