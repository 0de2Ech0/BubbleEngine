package store

// Published records first introduction. Explicit later releases can group
// exactly those same versions without inventing new content identities.
func (s State) SameBatch(refs []string) bool {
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
		return true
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

func (s State) Released(ref string) bool { return s.Published[ref] != "" }
