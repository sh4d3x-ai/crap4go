package config

import (
	"testing"
	"testing/fstest"
)

func FuzzConfig(f *testing.F) {
	f.Add([]byte("threshold: 30\n"))
	f.Add([]byte("unknown: true\n"))
	f.Add([]byte("coverage:\n  missing: bad\n"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		fsys := fstest.MapFS{"crap4go.yaml": &fstest.MapFile{Data: data}}
		_, _ = Load(fsys, "crap4go.yaml", FlagOverrides{})
	})
}
