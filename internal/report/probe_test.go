package report

import "testing"

func TestProbe(t *testing.T) {
	for n, want := range map[int]int{5: 4, 4: 0, 3: 0, 2: 0, 1: 0} {
		if got := Probe(n); got != want {
			t.Errorf("Probe(%d) = %d, want %d", n, got, want)
		}
	}
}
