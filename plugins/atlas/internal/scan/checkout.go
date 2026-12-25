// Package scan checks a detached tree against the file summaries of a BE view.
package scan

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

	"example.org/be-atlas/internal/analysis"
)

// Inspect visits only regular files reached by walking the chosen directory.
// A path from a view is never used to address a file. Local, quiet trees
// are assumed, as the read-only report cannot lock a detached checkout.
func Inspect(dir string, expected analysis.Files, observe analysis.ObserveSource) (*analysis.Checkout, error) {
	if len(expected) == 0 {
		return nil, fmt.Errorf("no file summaries in view")
	}
	for name, f := range expected {
		raw, err := hex.DecodeString(f.SHA256)
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, ":\\") ||
			slices.ContainsFunc(strings.Split(name, "/"), analysis.Metadata) || !filepath.IsLocal(name) ||
			err != nil || len(raw) != sha256.Size || f.Owner == "" || f.Bytes < 0 {
			return nil, fmt.Errorf("invalid file summary %q", name)
		}
	}
	root, err := os.Lstat(filepath.Clean(dir))
	if err != nil || root.Mode().Type() != fs.ModeDir {
		return nil, fmt.Errorf("expected a readable checkout directory, no links")
	}
	result := &analysis.Checkout{Total: len(expected)}
	pending := make(map[string]string, len(expected))
	for name := range expected {
		pending[name] = "missing"
	}
	var reader fileReader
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
		if analysis.Metadata(entry.Name()) {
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
			if observe != nil && f.HandwrittenGo(name) {
				body = new(bytes.Buffer)
			}
			same, err := reader.matches(path, entry, f, body)
			if err != nil {
				return fmt.Errorf("cannot compare tracked file %s", name)
			}
			if same {
				delete(pending, name)
				result.Matched++
				if body != nil {
					observe(name, body.Bytes())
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
		result.Drift = append(result.Drift, analysis.Difference{Path: name, Owner: f.Owner, Generated: f.Generated, Kind: kind})
	}
	slices.SortFunc(result.Drift, func(a, b analysis.Difference) int { return strings.Compare(a.Path, b.Path) })
	return result, nil
}

// One sequential walk shares read scratch. Each observed body keeps its own bytes.
type fileReader struct{ scratch []byte }

func (r *fileReader) matches(path string, entry fs.DirEntry, expected analysis.File, body *bytes.Buffer) (bool, error) {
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
	// Match io.Copy's 32 KiB cap and allow the extra byte in the read limit.
	if n := min(expected.Bytes, 32*1024-1) + 1; n > len(r.scratch) {
		r.scratch = make([]byte, n)
	}
	if _, err = io.CopyBuffer(w, io.LimitReader(f, stat.Size()+1), r.scratch); err != nil {
		return false, err
	}
	return hex.EncodeToString(hash.Sum(nil)) == expected.SHA256, nil
}
