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
	want := []Function{{"quote.go:4", "Quote", 3, 6, true, true}, {"quote.go:11", "hidden", 1, 1, false, false}}
	if q.Parsed != 1 || q.Docs != 1 || q.Public != 1 || !slices.Equal(q.Functions, want) || !slices.Equal(q.Invalid, []string{"broken.go"}) {
		t.Fatalf("unexpected Go sample: %+v", q)
	}
}
