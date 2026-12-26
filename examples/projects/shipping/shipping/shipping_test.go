package shipping

import "testing"

func TestPolicy(t *testing.T) {
	for _, amount := range []int{-1, 2499, 2500, 2700, 2999, 3000} {
		free, err := Eligible(amount)
		fee, other := Quote(amount)
		if amount < 0 {
			if err == nil || other == nil {
				t.Fatal("invalid order accepted")
			}
			continue
		}
		if err != nil || other != nil || free != (fee == 0) || fee < 0 {
			t.Fatalf("amount %d, eligible=%v, fee=%d, errors %v %v", amount, free, fee, err, other)
		}
	}
}
