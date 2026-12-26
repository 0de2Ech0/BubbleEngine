package tree

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

// ReadTree is opt-in. An ordinary "publish unit" cannot absorb a pending
// edit under unit/rules merely because both live under one directory.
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

// A missing file has an empty digest, distinct from the digest of zero bytes.
type fileState struct {
	hash string
	same bool
	err  error
}

// Check every managed path through Current. On large exports, overlap at
// most four reads. Keep one result per sorted name so the first refusal
// and the order of reported changes do not depend on the filesystem.
func readManaged(dir string, v emit.View, names []string) []fileState {
	const batch = 32
	workers := min(4, runtime.GOMAXPROCS(0), (len(names)+batch-1)/batch)
	results := make([]fileState, len(names))
	read := func(start int) {
		for i := start; i < len(names); i += workers {
			name := names[i]
			data, hash, err := Current(dir, name)
			results[i] = fileState{hash, bytes.Equal(data, v.Files[name].Data), err}
			if err != nil {
				return
			}
		}
	}
	var group sync.WaitGroup
	for start := 1; start < workers; start++ {
		group.Go(func() { read(start) })
	}
	read(0)
	group.Wait()
	return results
}

func compare(dir string, v emit.View, hashes map[string]string) (Delta, error) {
	d := Delta{[]string{}, []string{}, []string{}, []string{}}
	names := model.Keys(v.Files)
	states := readManaged(dir, v, names)
	for i, name := range names {
		s := states[i]
		if s.err != nil {
			return d, s.err
		}
		if hashes != nil {
			hashes[name] = s.hash
		}
		switch {
		case s.hash == "":
			d.Missing = append(d.Missing, name)
		case s.same:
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
			// An untracked path can still name a stored, unprojected input.
			_, owned := p.Files[name]
			if owned || !available[file] || path.Base(name) == "zz_bubble.go" || path.Base(name) == "zz_bubble_test.go" ||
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
	d, err := readFiles(dir, view, at)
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
		if generatedDoc(name, data) {
			return Draft{}, fmt.Errorf("%s: reserved generated file", file)
		}
		data, err = view.StoreFile(p, name, data)
		if err != nil {
			return Draft{}, err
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
	if _, known := db[p.Ref]; !known || len(d.Changed) > 0 {
		d.Ref = db.Put(d.Asset)
	}
	return d, nil
}
