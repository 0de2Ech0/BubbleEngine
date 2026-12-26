// Package scan reads a quiet detached tree. No name supplied by a view is
// used to open a file. Only verified bytes from the walk reach a Go parser.
package scan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"example.org/be-clean/internal/quality"
	"example.org/be-clean/internal/review"
)

// Inspect includes all declared build targets and never follows child links.
func Inspect(dir string, files review.Files) (*review.Checkout, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("no file summaries in view")
	}
	dir = filepath.Clean(dir)
	st, err := os.Lstat(dir)
	if err != nil || st.Mode().Type() != fs.ModeDir {
		return nil, fmt.Errorf("expected a detached directory, no links")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	disk := root.FS()
	c := &review.Checkout{Total: len(files)}
	pending := map[string]string{}
	for name, f := range files {
		pending[name] = "missing"
		if f.Source(name) {
			if strings.HasSuffix(name, "_test.go") {
				c.TestFiles++
			} else {
				c.Sources++
			}
		}
	}
	err = fs.WalkDir(disk, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if review.Metadata(e.Name()) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		f, tracked := files[name]
		if e.IsDir() {
			if tracked {
				pending[name] = "type"
			}
			return nil
		}
		if !e.Type().IsRegular() {
			c.Special++
			if tracked {
				pending[name] = "type"
			}
			return nil
		}
		if !tracked {
			c.Extra++
			return nil
		}
		return measure(disk, e, name, f, c, pending)
	})
	if err != nil {
		return nil, err
	}
	for name, kind := range pending {
		c.Drift = append(c.Drift, review.Drift{Path: name, Kind: kind})
	}
	slices.SortFunc(c.Drift, func(a, b review.Drift) int { return strings.Compare(a.Path, b.Path) })
	return c, nil
}

// Hash and retain the very same bytes. Never reopen a path for analysis.
func verified(disk fs.FS, e fs.DirEntry, name string, f review.File) ([]byte, bool, error) {
	info, err := e.Info()
	if err != nil || !info.Mode().IsRegular() || info.Size() != f.Bytes {
		return nil, false, err
	}
	src, err := disk.Open(name)
	if err != nil {
		return nil, false, err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(info, st) {
		return nil, false, fmt.Errorf("changed during inspection")
	}
	h := sha256.New()
	var w io.Writer = h
	var b bytes.Buffer
	if f.Source(name) {
		if f.Bytes > 32<<20 {
			return nil, false, fmt.Errorf("Go file exceeds 32 MiB inspection limit")
		}
		w = io.MultiWriter(h, &b)
	}
	n, err := io.Copy(w, io.LimitReader(src, f.Bytes+1))
	return b.Bytes(), n == f.Bytes && hex.EncodeToString(h.Sum(nil)) == f.SHA256, err
}

func observe(c *review.Checkout, name string, body []byte) bool {
	sample := review.Source{Path: name}
	if strings.HasSuffix(name, "_test.go") {
		tests, err := testCases(name, body)
		if err != nil {
			return false
		}
		c.ParsedTests++
		c.Tests += len(tests)
		sample.Tests = tests
	} else {
		var q quality.Survey
		q.Observe(name, body)
		if q.Parsed == 0 {
			return false
		}
		c.Parsed++
		c.Public += q.Public
		c.Documented += q.Docs
		for _, f := range q.Functions {
			sample.Functions = append(sample.Functions, review.Function(f))
		}
	}
	sample.Identifiers = exportedNames(name, body)
	c.Samples = append(c.Samples, sample)
	return true
}

// Count possible references, conservatively including unrelated selectors
// with the same spelling. Comments and string literals cannot be calls.
func exportedNames(name string, body []byte) map[string]bool {
	names := map[string]bool{}
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile(name, -1, len(body)), body, nil, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return names
		}
		if tok == token.IDENT && token.IsExported(lit) {
			names[lit] = true
		}
	}
}

func measure(disk fs.FS, e fs.DirEntry, name string, f review.File, c *review.Checkout, pending map[string]string) error {
	body, ok, err := verified(disk, e, name, f)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if !ok {
		pending[name] = "modified"
		return nil
	}
	c.Matched++
	delete(pending, name)
	if f.Source(name) && !observe(c, name, body) {
		pending[name] = "unparseable"
	}
	return nil
}
