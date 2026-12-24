package transitions

import (
	b "example.org/bubbleengine/internal/boundary"
	"strings"
)

func Input(id int) (string, []b.Port, []b.Port) {
	first := b.Port{ID: "Quote", Dir: "give", Sig: "func(o.Order) error", Imports: map[string]string{"o": "sample.local/order"}}
	old := []b.Port{first, {ID: "Ready", Dir: "give", Sig: "func() bool"}}
	next := append([]b.Port(nil), old...)
	switch id {
	case 1:
		next = nil
	case 2:
		next[0].Dir = "need"
	case 3:
		next = append(next, b.Port{ID: "Read", Dir: "need", Sig: "func() int"})
	case 4:
		next[0].Sig = "func(d.Order) error"
		next[0].Imports = map[string]string{"d": "sample.local/order"}
	case 5:
		next[0].Imports = map[string]string{"o": "other.local/order"}
	}
	return "basket", old, next
}

// The consumer requires the location on refusals, without specifying how
// many diagnostics to aggregate or in what order to present them.
func Observe(at string, current, proposed []b.Port, failure error) (map[string]int, error) {
	if failure == nil {
		return map[string]int{"accepted": 1}, nil
	}
	if !strings.Contains(failure.Error(), at+".") {
		return nil, failure
	}
	return map[string]int{"accepted": 0}, nil
}
