package tree

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
)

// ReadTree is opt-in. An ordinary "publish north" cannot absorb a pending
// edit under north/rules merely because both live under one directory.
func ReadTree(dir string, view emit.View, at string, db model.Catalog) (Draft, error) {
	return ReadSelection(dir, view, at, db, true, nil)
}

// Changes compares only managed bytes. Untracked paths are names, never
// contents, until the user selects individual files for inclusion.
type Delta struct {
	Modified  []string `json:"modified"`
	Missing   []string `json:"missing"`
	Generated []string `json:"generated"`
	Untracked []string `json:"untracked"`
}

func Changes(dir string, v emit.View) (Delta, error) {
	return compare(dir, v, nil)
}

// Freeze includes dirty managed bytes and names of unrelated files. Their
// contents are private and cannot participate in the build unless selected.
func Freeze(dir string, v emit.View) (string, error) {
	hashes := map[string]string{}
	delta, err := compare(dir, v, hashes)
	if err != nil {
		return "", err
	}
	return model.Digest(model.Encode([]any{hashes, delta.Untracked})), nil
}

func compare(dir string, v emit.View, hashes map[string]string) (Delta, error) {
	d := Delta{[]string{}, []string{}, []string{}, []string{}}
	for _, name := range model.Keys(v.Files) {
		_, hash, err := Current(dir, name)
		if err != nil {
			return d, err
		}
		if hashes != nil {
			hashes[name] = hash
		}
		switch {
		case hash == "":
			d.Missing = append(d.Missing, name)
		case hash == Fingerprint(v, name):
		case v.Files[name].Generated:
			d.Generated = append(d.Generated, name)
		default:
			d.Modified = append(d.Modified, name)
		}
	}
	err := filepath.WalkDir(dir, func(file string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == dir {
			return nil
		}
		if e.IsDir() {
			if e.Name() == ".bubble" || e.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		name, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if _, ok := v.Files[name]; !ok {
			d.Untracked = append(d.Untracked, name)
		}
		return nil
	})
	return d, err
}

// ReadSelection never infers ownership from a directory prefix. Explicit
// file names are relative to the position that will own the new bytes.
func ReadSelection(dir string, view emit.View, at string, db model.Catalog, descend bool, add []string) (Draft, error) {
	extras := map[string][]string{}
	if len(add) > 0 {
		changes, err := Changes(dir, view)
		if err != nil {
			return Draft{}, err
		}
		available := map[string]bool{}
		for _, name := range changes.Untracked {
			available[name] = true
		}
		for _, spec := range add {
			owner, name, ok := strings.Cut(spec, ":")
			if !ok || !model.SafeName(name) || (owner != at && (!descend || at != "." && !strings.HasPrefix(owner, at+"/"))) {
				return Draft{}, fmt.Errorf("%s: expected SLOT:FILE within %s", spec, at)
			}
			p, err := view.Root.Find(owner)
			if err != nil {
				return Draft{}, err
			}
			file := path.Join(p.Dir, name)
			if !available[file] || path.Base(name) == "zz_bubble.go" || path.Base(name) == "zz_bubble_test.go" ||
				(strings.HasSuffix(name, ".go") && (p.Go == "" || path.Dir(name) != ".")) {
				return Draft{}, fmt.Errorf("%s: not an available new file for %s", file, owner)
			}
			delete(available, file)
			extras[owner] = append(extras[owner], name)
		}
	}
	return readSelection(dir, view, at, db, descend, extras)
}

func readSelection(dir string, view emit.View, at string, db model.Catalog, descend bool, extras map[string][]string) (Draft, error) {
	p, err := view.Root.Find(at)
	if err != nil {
		return Draft{}, err
	}
	d, err := ReadDraft(dir, view, at)
	if err != nil {
		return Draft{}, err
	}
	for _, name := range extras[at] {
		file := path.Join(p.Dir, name)
		data, hash, err := Current(dir, file)
		if err != nil {
			return Draft{}, err
		}
		if hash == "" {
			return Draft{}, fmt.Errorf("%s: missing new file", file)
		}
		d.Asset.Files[name] = data
		d.Changed = append(d.Changed, file)
	}
	if descend {
		d.Asset.Slots = append([]model.Slot(nil), d.Asset.Slots...)
		for i, s := range p.Slots {
			next, err := readSelection(dir, view, p.Children[s.ID].Path, db, true, extras)
			if err != nil {
				return Draft{}, err
			}
			d.Asset.Slots[i].Ref = next.Ref
			d.Changed = append(d.Changed, next.Changed...)
		}
	}
	sort.Strings(d.Changed)
	d.Ref = db.Put(d.Asset)
	return d, nil
}
