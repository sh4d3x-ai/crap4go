package same_line

import "testing"

func TestA(t *testing.T) {
	if A() != 1 {
		t.Fatal("A returned wrong value")
	}
}
