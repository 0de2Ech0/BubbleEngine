package store

func (s State) SameBatch(refs []string) bool { return s.Ledger().SameBatch(refs) }

func (s State) Released(ref string) bool { return s.Published[ref] != "" }
