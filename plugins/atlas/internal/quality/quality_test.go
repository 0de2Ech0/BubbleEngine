package quality

import (
	"slices"
	"testing"
)

func TestObserveUsesSuppliedBytesAndPhysicalLines(t *testing.T) {
	var q Survey
	q.Observe("quote.go", []byte(`package quote
//line fake.go:200
// Quote compares two bounds.
func Quote(x int) bool {
    switch {
    case x < 0 || x > 2: return false
    default: return true
    }
}
func Local()
func hidden() { _ = func(){ for {} } }
`))
	q.Observe("broken.go", []byte("???"))
	want := []function{{"quote.go:4", "Quote", 3}, {"quote.go:11", "hidden", 1}}
	if q.parsed != 1 || q.docs != 1 || q.public != 1 || !slices.Equal(q.functions, want) || !slices.Equal(q.invalid, []string{"broken.go"}) {
		t.Fatalf("unexpected Go sample: %+v", q)
	}
}
