package store

import (
	"fmt"
	"os"

	"example.org/bubbleengine/internal/model"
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
	return saveNew(name, append(model.Encode(value), '\n'))
}
func saveNew(name string, data []byte) error {
	out, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	if _, err = out.Write(data); err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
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
	if err := saveNew(file, data); err != nil {
		return nil, err
	}
	return map[string]any{"root": ref, "objects": len(s.Objects), "sha256": model.Digest(data)}, nil
}
