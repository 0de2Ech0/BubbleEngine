package price

import "testing"

func TestNegativeWeight(t *testing.T) {
	if n, err := Quote(-1); err == nil || n != 0 {
		t.Fatal(n, err)
	}
}
