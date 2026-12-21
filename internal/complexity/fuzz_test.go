package complexity

import (
	"testing"
	"testing/fstest"
)

func FuzzComplexity(f *testing.F) {
	seeds := []string{
		"package p\nfunc F() {}",
		"package p\nfunc F(x bool) { if x { for {} } }",
		"package p\nfunc (",
		"",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = Analyze(fstest.MapFS{
			"fuzz.go": &fstest.MapFile{Data: data},
		}, "example.com/fuzz", Options{})
	})
}

func BenchmarkComplexity(b *testing.B) {
	fsys := fstest.MapFS{
		"bench.go": &fstest.MapFile{Data: []byte(`package bench
func Work(xs []int, ok bool) int {
	total := 0
	for _, x := range xs {
		if ok && x > 0 {
			total += x
		}
	}
	return total
}`)},
	}

	b.ReportAllocs()
	for b.Loop() {
		if _, err := Analyze(fsys, "example.com/bench", Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
