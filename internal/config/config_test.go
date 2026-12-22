package config

import (
	"testing"
	"testing/fstest"
)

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
`)}}
	cfg, err := Load(fsys, "crap4go.yaml", FlagOverrides{})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Coverage.Profile != "cover.out" || cfg.Coverage.Missing != MissingSkip {
		t.Fatalf("coverage = %#v", cfg.Coverage)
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
