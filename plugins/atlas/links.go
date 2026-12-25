package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"example.org/be-atlas/internal/analysis"
)

type guidePaths struct{ view, receipt, proposal, checkout, out string }

func resolved(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func (p guidePaths) checkOutputs(other ...string) error {
	root := ""
	if p.checkout != "" {
		real, err := resolved(p.checkout)
		if err != nil {
			return err
		}
		root = real
	}
	for _, name := range append(other, p.out) {
		if name == "" {
			continue
		}
		dir, err := resolved(filepath.Dir(name))
		if err != nil {
			return err
		}
		for {
			if root != "" && strings.EqualFold(root, dir) {
				return fmt.Errorf("write guide outputs outside the checkout")
			}
			if _, err := os.Lstat(filepath.Join(dir, ".bubble")); !os.IsNotExist(err) {
				return fmt.Errorf("write guide outputs outside BE workspaces")
			}
			next := filepath.Dir(dir)
			if next == dir {
				break
			}
			dir = next
		}
	}
	return nil
}

// Only link to inputs below the note's directory. Avoid disclosing any
// host parent directory or interpreting user data as Markdown or a URL.
func (p guidePaths) target(destination string) string {
	if destination == "" {
		return ""
	}
	base, err := filepath.Abs(filepath.Dir(p.out))
	if err != nil {
		return ""
	}
	target, err := filepath.Abs(destination)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, segment := range parts {
		if segment == "." || segment == ".." || analysis.Metadata(segment) || strings.ContainsAny(segment, "\\:") || analysis.Display(segment) != segment {
			return ""
		}
		parts[i] = url.PathEscape(segment)
	}
	return strings.Join(parts, "/")
}

func (p guidePaths) links(g *analysis.Guide) analysis.Links {
	links := analysis.Links{View: p.target(p.view)}
	if p.proposal != "" {
		links.Proposal = new(p.target(p.proposal))
	}
	if p.receipt != "" {
		links.Receipt = new(p.target(p.receipt))
	}
	if p.checkout == "" {
		return links
	}
	links.Files = map[string]string{}
	add := func(paths []string) {
		for _, name := range paths {
			if filepath.IsLocal(name) && !strings.ContainsAny(name, ":\\[]") {
				links.Files[name] = p.target(filepath.Join(p.checkout, filepath.FromSlash(name)))
			}
		}
	}
	for _, site := range g.Sites {
		add(site.Sources)
		add(site.Generated)
	}
	return links
}
