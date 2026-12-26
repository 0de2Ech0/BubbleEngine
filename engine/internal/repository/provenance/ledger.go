package provenance

import (
	"fmt"
	"maps"
	"slices"

	"example.org/bubbleengine/internal/selection/model"
)

// Only previously committed operations can account for a publication.
// Reconstruct the introduction of every dependency in chronological order.
func (s Ledger) Check(root string, db model.Catalog) error {
	if len(s.History) == 0 || len(s.History) > MaxEntries || len(s.Published) != len(db) {
		return fmt.Errorf("invalid publication history")
	}
	if err := s.CheckDeliveries(); err != nil {
		return err
	}

	seen := map[string]bool{}
	published := map[string]string{}
	var add func(string, string) error
	add = func(ref, op string) error {
		if published[ref] != "" {
			return nil
		}
		b, ok := db[ref]
		if !ok || s.Published[ref] != op {
			return fmt.Errorf("incorrect publication index for %s at %s", ref, op)
		}
		published[ref] = op
		for _, child := range b.Dependencies() {
			if err := add(child, op); err != nil {
				return err
			}
		}
		return nil
	}
	var head, op string
	receipt := 0
	for _, event := range s.History {
		if event.Previous != head || event.Root == "" || event.Action == "" || !ValidHex(event.Op, 32) || seen[event.Op] {
			return fmt.Errorf("broken operation chain at %s", event.Op)
		}
		seen[event.Op] = true
		for _, key := range model.Keys(event.Selections) {
			if _, err := model.SplitSlot(key); err != nil {
				return err
			}
			if err := add(event.Selections[key], event.Op); err != nil {
				return err
			}
		}
		for _, ref := range []string{event.Ref, event.Root} {
			if err := add(ref, event.Op); err != nil {
				return err
			}
		}
		head, op = event.Root, event.Op
		for receipt < len(s.Deliveries) && s.Deliveries[receipt].After == op {
			d := s.Deliveries[receipt]
			for _, ref := range d.Added {
				if err := add(ref, d.ID); err != nil {
					return err
				}
			}
			if published[d.Target] == "" {
				return fmt.Errorf("unavailable delivery target %s", d.Target)
			}
			for _, e := range d.History {
				for _, ref := range e.Refs() {
					if published[ref] == "" {
						return fmt.Errorf("premature receipt for %s", ref)
					}
				}
			}
			receipt++
		}
	}
	if head != root || !maps.Equal(s.Published, published) {
		return fmt.Errorf("inconsistent root or unaccounted publications")
	}
	return nil
}

// Append creates an isolated publication index. No caller can choose the
// anchor, change the selected root or reassign an earlier publication.
func (s Ledger) Append(id string, incoming Delivery, db model.Catalog) (Ledger, error) {
	if len(s.History) == 0 || s.Published == nil {
		return Ledger{}, fmt.Errorf("missing local history")
	}
	var d Delivery
	if err := model.Decode(model.Encode(incoming), &d); err != nil {
		return Ledger{}, err
	}
	head := s.History[len(s.History)-1]
	d.ID, d.After = id, head.Op
	next := s
	next.Published = maps.Clone(s.Published)
	next.Deliveries = append(slices.Clone(s.Deliveries), d)
	for _, ref := range d.Added {
		if s.Published[ref] != "" {
			return Ledger{}, fmt.Errorf("already published %s", ref)
		}
		next.Published[ref] = id
	}
	if err := next.Check(head.Root, db); err != nil {
		return Ledger{}, err
	}
	return next, nil
}
