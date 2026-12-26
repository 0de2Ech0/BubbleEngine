package tree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

type Draft struct {
	Asset   model.Bubble `json:"-"`
	Ref     string       `json:"ref"`
	Changed []string     `json:"changed"`
}

type Write struct {
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Outside resolves existing parent links before checking a new destination.
func Outside(project, file string) (string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	real := filepath.Join(parent, filepath.Base(abs))
	rel, err := filepath.Rel(base, real)
	if err == nil && filepath.IsLocal(rel) {
		return "", fmt.Errorf("choose a path outside the project")
	}
	if !model.SafeName(filepath.Base(real)) {
		return "", fmt.Errorf("unsafe destination name")
	}
	return real, nil
}

// CheckedPath walks existing parents first. A missing suffix is valid for
// a write. No observed link may redirect a managed file out of the tree.
func CheckedPath(dir, name string) (string, error) {
	if !model.SafeName(name) {
		return "", fmt.Errorf("unsafe path %q", name)
	}
	at := dir
	for _, part := range strings.Split(name, "/") {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s: refusing link or special file", at)
		}
	}
	return filepath.Join(dir, filepath.FromSlash(name)), nil
}

func Current(dir, name string) ([]byte, string, error) {
	file, err := CheckedPath(dir, name)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return data, model.Digest(data), nil
}

func LoadRecipe(file string, db model.Catalog) (string, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	var r model.Recipe
	if err = model.Decode(raw, &r); err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}
	for i, d := range r.Assets {
		if d.Source == "" {
			continue
		}
		if d.Files != nil {
			return "", fmt.Errorf("%s: choose source or inline files", d.ID)
		}
		dir, err := CheckedPath(filepath.Dir(file), d.Source)
		if err != nil {
			return "", err
		}
		files, err := ScanFiles(dir)
		if err != nil {
			return "", fmt.Errorf("%s: %w", d.ID, err)
		}
		r.Assets[i].Files = files
	}
	return r.Resolve(db)
}

func ScanFiles(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == dir && entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !model.SafeName(rel) {
			return fmt.Errorf("unsafe source path %q", rel)
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s: expected regular file", name)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		files[rel] = data
		return nil
	})
	return files, err
}

// ReadDraft collects a single occurrence. Changes to an unrelated position
// cannot leak into that publication, even when the two refs are equal.
func ReadDraft(dir string, view emit.View, at string) (Draft, error) {
	d, err := readFiles(dir, view, at)
	if err == nil && len(d.Changed) > 0 {
		d.Ref = model.Reference(d.Asset)
	}
	return d, err
}

// Reuse the verified selection when every native input matches. A tree
// draft will hash any edited owner once, after adding files and child pins.
func readFiles(dir string, view emit.View, at string) (Draft, error) {
	p, err := view.Root.Find(at)
	if err != nil {
		return Draft{}, err
	}
	b := p.Bubble
	// Start with the stored inputs. Mounted module metadata has no host
	// file to read back. Overlay only edits to visible handwritten files.
	b.Files = make(map[string][]byte, len(p.Files))
	maps.Copy(b.Files, p.Files)
	edits := []string{}
	for _, name := range model.Keys(view.Files) {
		file := view.Files[name]
		if file.Owner != at {
			continue
		}
		data, hash, err := Current(dir, name)
		if err != nil {
			return Draft{}, err
		}
		if hash == "" {
			return Draft{}, fmt.Errorf("%s: missing managed file", name)
		}
		if hash != model.Digest(file.Data) {
			if file.Generated {
				return Draft{}, fmt.Errorf("%s: generated file was edited", name)
			}
			data, err = view.StoreFile(p, file.Name, data)
			if err != nil {
				return Draft{}, err
			}
			b.Files[file.Name] = data
			edits = append(edits, name)
		}
	}
	return Draft{b, p.Ref, edits}, nil
}

func Fingerprint(v emit.View, name string) string {
	if f, ok := v.Files[name]; ok {
		return model.Digest(f.Data)
	}
	return ""
}

// PlanFiles treats absence as a distinct value and never promises to
// overwrite a third value. An unselected edit has no write in this plan.
func PlanFiles(dir string, before, after emit.View) ([]Write, error) {
	names := map[string]bool{}
	for name := range before.Files {
		names[name] = true
	}
	for name := range after.Files {
		names[name] = true
	}
	ordered := model.Keys(names)
	if err := model.CheckPaths(ordered); err != nil {
		return nil, err
	}
	plan := []Write{}
	for _, name := range ordered {
		// Most files survive a selection unchanged. Compare their bytes
		// before hashing, keeping an absent file distinct from an empty one.
		a, had := before.Files[name]
		b, has := after.Files[name]
		if had && has && bytes.Equal(a.Data, b.Data) {
			continue
		}
		old, next := Fingerprint(before, name), Fingerprint(after, name)
		if old == next {
			continue
		}
		_, now, err := Current(dir, name)
		if err != nil {
			return nil, err
		}
		if now != old && now != next {
			return nil, fmt.Errorf("%s: conflict, keep current file", name)
		}
		plan = append(plan, Write{name, old, next})
	}
	return plan, nil
}
