package coverage

import (
	"strings"
	"testing"
)

func FuzzCoverageParser(f *testing.F) {
	seeds := []string{
		"mode: set\n",
		"mode: set\nexample.com/mod/a.go:1.1,2.2 3 1\n",
		"mode: count\n",
		"mode: atomic\n",
		"",
		"mode: set\nbroken\n",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(_ *testing.T, data string) {
		_, _ = ParseProfile(strings.NewReader(data), "example.com/mod")
	})
}
