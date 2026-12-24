package model

import (
	"fmt"
	"path"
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
	for _, at := range Keys(selected) {
		var err error
		root, err = db.Select(root, at, selected[at])
		if err != nil {
			return "", err
		}
	}
	return root, nil
}
