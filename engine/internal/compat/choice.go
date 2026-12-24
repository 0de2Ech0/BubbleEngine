package compat

import (
	"errors"
	"fmt"

	"example.org/bubbleengine/internal/boundary"
)

// Compatible collects independent discrepancies in declaration order.
// Duplicate offers make matching ambiguous and are rejected immediately.
func Compatible(at string, current, proposed []boundary.Port) error {
	byID := make(map[string]boundary.Port, len(proposed))
	for _, p := range proposed {
		if _, exists := byID[p.ID]; exists {
			return fmt.Errorf("%s.%s: duplicate port", at, p.ID)
		}
		byID[p.ID] = p
	}
	var problems []error
	for _, old := range current {
		p, found := byID[old.ID]
		if !found {
			problems = append(problems, fmt.Errorf("%s.%s: missing port", at, old.ID))
			continue
		}
		want, got := old.TypeID(), p.TypeID()
		if p.Dir != old.Dir || got != want {
			problems = append(problems, fmt.Errorf("%s.%s: need %s %s, got %s %s", at, old.ID, old.Dir, want, p.Dir, got))
		}
		delete(byID, old.ID)
	}
	for _, p := range proposed {
		if _, added := byID[p.ID]; added && p.Dir == "need" {
			problems = append(problems, fmt.Errorf("%s.%s: new dependency needs a provider", at, p.ID))
		}
	}
	return errors.Join(problems...)
}
