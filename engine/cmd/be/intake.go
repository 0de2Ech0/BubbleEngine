package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/store"
	"example.org/bubbleengine/internal/tree"
)

func importGo(dir string, args []string) (any, error) {
	if len(args) < 4 || args[1] != "--id" ||
		!(args[3] == "--preview" && len(args) == 4 || args[3] == "--expect" && len(args) == 5) {
		return nil, fmt.Errorf("import SOURCE --id NAME --preview | --expect DIGEST")
	}
	source, err := filepath.Abs(args[0])
	if err != nil {
		return nil, err
	}
	id := args[2]
	src, err := os.Stat(source)
	if err != nil {
		return nil, err
	}
	target, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	inPlace := os.SameFile(src, target)
	r, err := newTarget(dir, inPlace)
	if err != nil {
		return nil, err
	}
	if !inPlace {
		checkSource := func() error {
			if _, err := os.Lstat(filepath.Join(source, ".bubble")); !os.IsNotExist(err) {
				return fmt.Errorf("existing project metadata at source, use a snapshot")
			}
			return nil
		}
		if err := checkSource(); err != nil {
			return nil, err
		}
		guard(r, checkSource)
		rel, err := filepath.Rel(source, dir)
		if err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("output inside source")
		}
	}
	plan, err := tree.PreviewGo(source, id, r.DB)
	if err != nil {
		return nil, err
	}
	if args[3] == "--preview" {
		return plan, nil
	}
	if args[4] != plan.Digest {
		return plan, fmt.Errorf("import plan changed, preview again")
	}
	guard(r, func() error {
		current, err := tree.PreviewGo(source, id, model.Catalog{})
		if err != nil {
			return err
		}
		if current.Digest != plan.Digest {
			return fmt.Errorf("import inputs changed, preview again")
		}
		return nil
	})
	return startProject(r, "import", plan.Root)
}

func receive(r *store.Repo, file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	snapshot, err := store.DecodeSnapshot(data)
	if err != nil {
		return "", err
	}
	for k, v := range snapshot.Objects {
		r.DB[k] = v
	}
	return snapshot.Root, nil
}

func mount(r *store.Repo, old emit.View, c change, name, file string) (any, error) {
	root := old.Root
	if root.Go != "" || !model.ValidID(name) || name == "self" || root.Children[name] != nil {
		return nil, fmt.Errorf("mount needs a free slot in a composite root")
	}
	ref, err := receive(r, file)
	if err != nil {
		return nil, err
	}
	child := r.DB[ref]
	if child.Go == "" || child.Files["go.mod"] == nil {
		return nil, fmt.Errorf("mount requires a standalone Go library project")
	}
	b := root.Bubble
	b.Slots = append(slices.Clone(b.Slots), model.Slot{ID: name, Ref: ref})
	candidate := r.DB.Put(b)
	r.Guard = func() error {
		now, err := receive(r, file)
		if err != nil {
			return err
		}
		if now != ref {
			return fmt.Errorf("source snapshot changed")
		}
		return nil
	}
	return activate(r, old, c, candidate, ref, name)
}
