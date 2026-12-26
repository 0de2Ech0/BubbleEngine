package price

import "testing"

func TestWindowsPrice(t *testing.T) {
	if n, err := Quote(3); err != nil || n != 3*unit || n < 1 {
		t.Fatal(n, err)
	}
}
