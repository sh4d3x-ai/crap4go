// Package config loads and validates crap4go configuration.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// MissingPolicy controls functions absent from a coverage profile.
type MissingPolicy string

const (
	// MissingZero assigns zero coverage to missing functions.
	MissingZero MissingPolicy = "zero"
	// MissingSkip skips missing functions.
	MissingSkip MissingPolicy = "skip"
)

// CrapConfig controls CRAP gate settings.
type CrapConfig struct {
	Enabled   bool    `yaml:"enabled"`
	Threshold float64 `yaml:"threshold"`
}

// CoverageConfig controls coverage loading and test execution.
type CoverageConfig struct {
	Profile  string        `yaml:"profile"`
	RunTests bool          `yaml:"run_tests"`
	Required bool          `yaml:"required"`
	Missing  MissingPolicy `yaml:"missing"`
}

// Config is the resolved application configuration.
type Config struct {
	Version      int            `yaml:"version"`
	Threshold    float64        `yaml:"threshold"`
	Sources      []string       `yaml:"sources"`
	Exclude      []string       `yaml:"exclude"`
	Crap         CrapConfig     `yaml:"crap"`
	Coverage     CoverageConfig `yaml:"coverage"`
	Deprecations []string       `yaml:"-"`
}

// FlagOverrides contains command-line values that take precedence.
type FlagOverrides struct {
	Threshold    *float64
	Coverprofile *string
	RunTests     *bool
	Format       *string
	Top          *int
	Changed      *bool
	Diff         *bool
	DiffBase     *string
}

// Load reads YAML, applies defaults, and then applies flag overrides.
func Load(fsys fs.FS, path string, overrides FlagOverrides) (Config, error) {
	cfg := defaultConfig()
	if fsys == nil {
		return Config{}, fmt.Errorf("load config: nil filesystem")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		path = "crap4go.yaml"
	}

	data, err := os.ReadFile(path)
	if err != nil {
		data, err = fs.ReadFile(fsys, path)
	}
	if err == nil {
		if err := decode(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("load config %q: %w", path, err)
		}
	} else if !isMissingConfig(err) {
		return Config{}, fmt.Errorf("load config %q: %w", path, err)
	}
	applyOverrides(&cfg, overrides)
	if err := validate(cfg); err != nil {
		return Config{}, fmt.Errorf("load config %q: %w", path, err)
	}
	return cfg, nil
}

func defaultConfig() Config {
	return Config{
		Version:   1,
		Threshold: 30,
		Sources:   []string{"./..."},
		Exclude:   []string{"**/*_test.go", "internal/mocks/**"},
		Crap: CrapConfig{
			Enabled:   true,
			Threshold: 30,
		},
		Coverage: CoverageConfig{
			Profile:  "coverage.out",
			RunTests: false,
			Required: true,
			Missing:  MissingZero,
		},
	}
}

func decode(data []byte, cfg *Config) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(cfg); err != nil {
		return fmt.Errorf("decode YAML: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("multiple YAML documents are not supported")
		}
		return fmt.Errorf("decode trailing YAML: %w", err)
	}
	var presence struct {
		Threshold *float64 `yaml:"threshold"`
		Crap      *struct {
			Threshold *float64 `yaml:"threshold"`
		} `yaml:"crap"`
	}
	if err := yaml.Unmarshal(data, &presence); err != nil {
		return fmt.Errorf("decode YAML fields: %w", err)
	}
	if presence.Crap == nil || presence.Crap.Threshold == nil {
		if presence.Threshold != nil {
			cfg.Crap.Threshold = *presence.Threshold
		}
	}
	if presence.Threshold != nil {
		cfg.Deprecations = append(cfg.Deprecations, "warning: config key \"threshold\" is deprecated; use \"crap.threshold\"")
	}
	return nil
}

func isMissingConfig(err error) bool {
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, fs.ErrInvalid) ||
		strings.Contains(err.Error(), "file does not exist") ||
		strings.Contains(err.Error(), "invalid argument")
}

func applyOverrides(cfg *Config, overrides FlagOverrides) {
	if overrides.Threshold != nil {
		cfg.Threshold = *overrides.Threshold
		cfg.Crap.Threshold = *overrides.Threshold
	}
	if overrides.Coverprofile != nil {
		cfg.Coverage.Profile = *overrides.Coverprofile
	}
	if overrides.RunTests != nil {
		cfg.Coverage.RunTests = *overrides.RunTests
	}
}

func validate(cfg Config) error {
	rules := []struct {
		check func(Config) error
	}{
		{validateVersion},
		{validateThresholds},
		{validateCoverage},
		{validateSources},
	}
	for _, rule := range rules {
		if err := rule.check(cfg); err != nil {
			return err
		}
	}
	return nil
}

func validateVersion(cfg Config) error {
	if cfg.Version != 1 {
		return fmt.Errorf("version must be 1")
	}
	return nil
}

func validateThresholds(cfg Config) error {
	if err := validateFiniteThreshold("threshold", cfg.Threshold); err != nil {
		return err
	}
	return validateFiniteThreshold("crap.threshold", cfg.Crap.Threshold)
}

func validateFiniteThreshold(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("%s must be a finite number", name)
	}
	if value < 0 {
		return fmt.Errorf("%s must be >= 0", name)
	}
	return nil
}

func validateCoverage(cfg Config) error {
	if strings.TrimSpace(cfg.Coverage.Profile) == "" {
		return fmt.Errorf("coverage.profile must not be empty")
	}
	if cfg.Coverage.Missing != MissingZero && cfg.Coverage.Missing != MissingSkip {
		return fmt.Errorf("coverage.missing must be zero or skip")
	}
	return nil
}

func validateSources(cfg Config) error {
	for _, source := range cfg.Sources {
		source = strings.TrimSpace(source)
		if source == "" {
			return fmt.Errorf("sources entries must not be empty")
		}
		if strings.HasPrefix(source, "-") {
			return fmt.Errorf("sources entries must not start with '-'")
		}
	}
	return nil
}
