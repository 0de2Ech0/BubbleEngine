package provenance

// Published records first introduction. Explicit later releases can group
// exactly those same versions without inventing new content identities.
func (s Ledger) SameBatch(refs []string) bool {
	if len(refs) == 0 {
		return false
	}
	batch := s.Published[refs[0]]
	same := true
	for _, ref := range refs {
		if s.Published[ref] == "" {
			return false
		}
		if s.Published[ref] != batch {
			same = false
		}
	}
	if same {
		// A transport receipt can contain versions from unrelated releases.
		// Only local publication can satisfy a joint-release obligation.
		for _, delivery := range s.Deliveries {
			if delivery.ID == batch {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	for _, e := range s.History {
		if e.Action != "publish" || len(e.Selections) < 2 {
			continue
		}
		found := map[string]bool{}
		for _, ref := range e.Selections {
			found[ref] = true
		}
		all := true
		for _, ref := range refs {
			if !found[ref] {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}
