package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func importGo(dir string, args []string) (any, error) {
	portable := len(args) > 3 && args[3] == "--portable"
	if portable {
		args = slices.Delete(slices.Clone(args), 3, 4)
	}
	if len(args) < 4 || args[1] != "--id" ||
		!(args[3] == "--preview" && len(args) == 4 || args[3] == "--expect" && len(args) == 5) {
		return nil, fmt.Errorf("import SOURCE --id NAME [--portable] --preview | --expect DIGEST")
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
	plan, err := tree.PreviewImport(source, id, r.DB, portable)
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
		current, err := tree.PreviewImport(source, id, model.Catalog{}, portable)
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

// Repair creates only confirmed, missing documents from the current root.
// No selection, history, authorization or test evidence is written.
func repairDocs(r *store.Repo, args []string) (any, error) {
	preview := len(args) == 1 && args[0] == "--preview"
	if !preview && (len(args) != 2 || args[0] != "--expect" || args[1] == "") {
		return nil, fmt.Errorf("repair-docs --preview | --expect DIGEST")
	}
	var out result
	err := r.ReadConsistent(func(locked store.Reading) error {
		v, err := emit.Render(r.DB, locked.State.Root)
		if err != nil {
			return err
		}
		files, digest, err := tree.MissingDocs(locked.Dir, v, locked.Base)
		if err != nil {
			return err
		}
		if err := locked.Check(r.DB); err != nil {
			return err
		}
		out = result{"root": locked.State.Root, "generated": files, "digest": digest, "preview": preview}
		if preview {
			return nil
		}
		if digest != args[1] {
			return fmt.Errorf("document repair plan changed, preview again")
		}
		// WriteTree creates each file exclusively. If interrupted, inspect
		// the remaining paths and obtain a fresh confirmation.
		missing := emit.View{Files: map[string]emit.File{}}
		for name := range files {
			missing.Files[name] = v.Files[name]
		}
		if err := tree.WriteTree(locked.Dir, missing); err != nil {
			return fmt.Errorf("incomplete document repair, check status --files before retrying: %w", err)
		}
		return nil
	})
	return out, err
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
	if child.Go == "" && len(child.Targets) == 0 || child.Files["go.mod"] == nil {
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
