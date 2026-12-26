package store

import (
	"fmt"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

type Snapshot struct {
	Format  int           `json:"format"`
	Root    string        `json:"root"`
	Objects model.Catalog `json:"objects"`
}

// Snapshots carry only the selected closure. Local approvals, users,
// outstanding drafts and prior test results are never transferred.
func SnapshotOf(db model.Catalog, root string) (Snapshot, error) {
	s := Snapshot{model.FormatVersion, root, model.Catalog{}}
	var collect func(ref string) error
	collect = func(ref string) error {
		if _, ok := s.Objects[ref]; ok {
			return nil
		}
		b, ok := db[ref]
		if !ok {
			return fmt.Errorf("missing object %q", ref)
		}
		if model.Reference(b) != ref {
			return fmt.Errorf("invalid object %q", ref)
		}
		s.Objects[ref] = b
		for _, child := range b.Dependencies() {
			if err := collect(child); err != nil {
				return err
			}
		}
		return nil
	}
	return s, collect(root)
}

func DecodeSnapshot(data []byte) (Snapshot, error) {
	var s Snapshot
	if err := model.Decode(data, &s); err != nil {
		return Snapshot{}, err
	}
	supported, err := Readable(s.Format)
	if err != nil || !supported {
		return Snapshot{}, fmt.Errorf("unsupported snapshot format %d", s.Format)
	}
	scope, err := SnapshotOf(s.Objects, s.Root)
	if err != nil {
		return Snapshot{}, err
	}
	if len(scope.Objects) != len(s.Objects) {
		return Snapshot{}, fmt.Errorf("unreachable objects in snapshot")
	}
	return s, nil
}

func SaveDocument(name string, value any) error {
	return tree.SaveNew(name, append(model.Encode(value), '\n'), 0644)
}

func (r *Repo) SaveSnapshot(file, ref string) (any, error) {
	if _, err := r.Load(ref); err != nil {
		return nil, err
	}
	s, err := SnapshotOf(r.DB, ref)
	if err != nil {
		return nil, err
	}
	data := model.Encode(s)
	if err := tree.SaveNew(file, data, 0644); err != nil {
		return nil, err
	}
	return map[string]any{"root": ref, "objects": len(s.Objects), "sha256": model.Digest(data)}, nil
}
