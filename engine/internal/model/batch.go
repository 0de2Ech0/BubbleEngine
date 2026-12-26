package model

import (
	"fmt"
	"maps"
	"path"
	"slices"
)

// Independent targets must not overlap. A selection is evaluated against
// the one original boundary at each position. No partial root is published.
func (db Catalog) SelectMany(root string, selected map[string]string) (string, error) {
	if len(selected) == 0 {
		return "", fmt.Errorf("no positions selected")
	}
	for _, at := range Keys(selected) {
		if _, err := SplitSlot(at); err != nil {
			return "", err
		}
		for child := at; child != "."; {
			parent := path.Dir(child)
			if _, ok := selected[parent]; ok {
				return "", fmt.Errorf("overlapping positions %s and %s", parent, at)
			}
			child = parent
		}
	}
	if len(selected) == 1 {
		for at, ref := range selected {
			return db.Select(root, at, ref)
		}
	}
	for _, at := range Keys(selected) {
		if err := db.checkChoice(root, at, selected[at], false); err != nil {
			return "", err
		}
	}
	return db.rebuild(root, map[string]Bubble{}, maps.Clone(selected))
}

// Fold the union of selected ancestor chains from leaves to root. Every
// explicit edit was checked against the original occurrence. A pin with no
// replacement yet names an edited owner. Only final objects are interned.
func (db Catalog) rebuild(base string, edited map[string]Bubble, pins map[string]string) (string, error) {
	paths := map[string]bool{}
	for at := range pins {
		for !paths[at] {
			paths[at] = true
			at = path.Dir(at)
		}
	}
	// A parent precedes all of its children in lexical order (root ".").
	copied := map[string]bool{}
	for _, at := range slices.Backward(Keys(paths)) {
		ref := pins[at]
		if ref == "" {
			ref = db.Put(edited[at])
			if _, ok := pins[at]; ok {
				pins[at] = ref
			}
		}
		if at == "." {
			return ref, nil
		}
		parent, id := path.Dir(at), path.Base(at)
		b, ok := edited[parent]
		if !ok {
			old, err := db.At(base, parent)
			if err != nil {
				return "", err
			}
			b = db[old]
		}
		if !copied[parent] {
			b.Slots = slices.Clone(b.Slots)
			copied[parent] = true
		}
		i := slices.IndexFunc(b.Slots, func(s Slot) bool { return s.ID == id })
		if i < 0 {
			return "", fmt.Errorf("overlapping change at %s", at)
		}
		b.Slots[i].Ref = ref
		edited[parent] = b
	}
	return "", fmt.Errorf("empty result")
}
