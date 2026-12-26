package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.org/be-clean/internal/review"
)

func input(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file %q", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) {
		return nil, fmt.Errorf("changed input %q", name)
	}
	const max = 128 << 20
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if len(b) > max {
		return nil, fmt.Errorf("input %q exceeds 128 MiB", name)
	}
	return b, err
}

type output struct {
	name string
	body []byte
}

func resolved(name string) (string, error) {
	path, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func destination(path, checkout string) (string, error) {
	name := filepath.Base(path)
	if !filepath.IsLocal(name) || strings.ContainsAny(name, ":\\") || strings.TrimRight(name, ". ") != name {
		return "", fmt.Errorf("invalid report name %q", name)
	}
	parent, err := resolved(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	dst := filepath.Join(parent, name)
	for _, part := range strings.Split(filepath.ToSlash(dst), "/") {
		if review.Metadata(part) {
			return "", fmt.Errorf("refusing metadata output %q", path)
		}
	}
	if checkout != "" {
		if rel, err := filepath.Rel(checkout, dst); err == nil && filepath.IsLocal(rel) {
			return "", fmt.Errorf("write reports outside the checkout")
		}
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		return "", fmt.Errorf("expected new output %q", path)
	}
	return dst, nil
}

// Check all names before creating any file. Exclusive creation also protects
// against an existing file appearing between preflight and write.
func writeReports(out io.Writer, checkout string, files ...output) error {
	var disk []output
	var stdout []byte
	for _, f := range files {
		switch f.name {
		case "":
			continue
		case "-":
			stdout = f.body
		default:
			disk = append(disk, f)
		}
	}
	if err := preflight(disk, checkout); err != nil {
		return err
	}
	for _, f := range disk {
		if err := f.create(); err != nil {
			return err
		}
	}
	if stdout != nil {
		_, err := out.Write(stdout)
		return err
	}
	return nil
}

func preflight(files []output, checkout string) error {
	if checkout != "" {
		dir, err := resolved(checkout)
		if err != nil {
			return err
		}
		checkout = dir
	}
	var names []string
	for i, f := range files {
		dst, err := destination(f.name, checkout)
		if err != nil {
			return err
		}
		for _, prior := range names {
			if strings.EqualFold(dst, prior) {
				return fmt.Errorf("repeated output %q", f.name)
			}
		}
		files[i].name = dst
		names = append(names, dst)
	}
	return nil
}

func (f output) create() error {
	dst, err := os.OpenFile(f.name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = dst.Write(f.body)
	closeErr := dst.Close()
	if err != nil {
		return err
	}
	return closeErr
}
