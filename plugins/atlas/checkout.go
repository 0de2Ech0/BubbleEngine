package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type difference struct {
	Path      string `json:"path"`
	Owner     string `json:"owner"`
	Generated bool   `json:"generated"`
	Kind      string `json:"kind"`
}

type checkout struct {
	Total   int          `json:"total"`
	Matched int          `json:"matched"`
	Extra   int          `json:"extra"`
	Special int          `json:"special"`
	Drift   []difference `json:"drift"`
}

func metadata(part string) bool {
	return strings.EqualFold(part, ".bubble") || strings.EqualFold(part, ".git")
}

// Only regular files reached by walking the chosen directory are opened.
// A path from a view is never used to address a file. Local, quiet trees
// are assumed, as the read-only report cannot lock a detached checkout.
func inspectCheckout(dir string, expected map[string]file, q *quality) (*checkout, error) {
	if len(expected) == 0 {
		return nil, fmt.Errorf("no file summaries in view")
	}
	for name, f := range expected {
		raw, err := hex.DecodeString(f.SHA256)
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, ":\\") ||
			slices.ContainsFunc(strings.Split(name, "/"), metadata) || !filepath.IsLocal(name) ||
			err != nil || len(raw) != sha256.Size || f.Owner == "" || f.Bytes < 0 {
			return nil, fmt.Errorf("invalid file summary %q", name)
		}
	}
	root, err := os.Lstat(filepath.Clean(dir))
	if err != nil || root.Mode().Type() != fs.ModeDir {
		return nil, fmt.Errorf("expected a readable checkout directory, no links")
	}
	result := &checkout{Total: len(expected)}
	pending := map[string]string{}
	for name := range expected {
		pending[name] = "missing"
	}
	err = filepath.WalkDir(filepath.Clean(dir), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot inspect checkout")
		}
		name, err := filepath.Rel(filepath.Clean(dir), path)
		if err != nil {
			return fmt.Errorf("expected local path")
		}
		if name == "." {
			return nil
		}
		if metadata(entry.Name()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name = filepath.ToSlash(name)
		f, tracked := expected[name]
		switch {
		case entry.Type() == fs.ModeDir:
			if tracked {
				pending[name] = "type"
			}
		case !entry.Type().IsRegular():
			if tracked {
				pending[name] = "type"
			} else {
				result.Special++
			}
			if entry.IsDir() {
				return fs.SkipDir
			}
		case !tracked:
			result.Extra++
		default:
			var body *bytes.Buffer
			if q != nil && category(name, f) == "go" {
				body = new(bytes.Buffer)
			}
			same, err := matches(path, entry, f, body)
			if err != nil {
				return fmt.Errorf("cannot compare tracked file %s", name)
			}
			if same {
				delete(pending, name)
				result.Matched++
				if body != nil {
					q.source(name, body.Bytes())
				}
			} else {
				pending[name] = "modified"
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for name, kind := range pending {
		f := expected[name]
		result.Drift = append(result.Drift, difference{name, f.Owner, f.Generated, kind})
	}
	slices.SortFunc(result.Drift, func(a, b difference) int { return strings.Compare(a.Path, b.Path) })
	return result, nil
}

func matches(path string, entry fs.DirEntry, expected file, body *bytes.Buffer) (bool, error) {
	stat, err := entry.Info()
	if err != nil {
		return false, err
	}
	if !stat.Mode().IsRegular() || stat.Size() != int64(expected.Bytes) {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(stat, now) || !now.Mode().IsRegular() {
		return false, fmt.Errorf("file changed during inspection")
	}
	hash := sha256.New()
	var w io.Writer = hash
	if body != nil {
		w = io.MultiWriter(hash, body)
	}
	if _, err = io.Copy(w, io.LimitReader(f, stat.Size()+1)); err != nil {
		return false, err
	}
	return hex.EncodeToString(hash.Sum(nil)) == expected.SHA256, nil
}
