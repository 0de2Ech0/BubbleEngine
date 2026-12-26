package emit

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// A colon cannot occur in an ordinary Go import path. It only occurs in a
// stored string literal, never in the module handed to Go.
const logical = "be:"

type imports struct {
	module string
	at     *graph.Position
	names  *graph.Namespace
}

func (m imports) local(pkg string) bool {
	return pkg == m.module || strings.HasPrefix(pkg, m.module+"/")
}

func (m imports) resolve(key string) (*graph.Position, error) {
	if m.names != nil {
		if key == "self" && m.at.Go != "" {
			return m.at, nil
		}
		if to := m.names.ByName[key]; to != nil {
			if to == m.at && to.Go != "" {
				return nil, fmt.Errorf("%s: use be:self for the current package", m.at.Path)
			}
			return to, nil
		}
	}
	return nil, fmt.Errorf("%s: unbound logical target %q", m.at.Path, key)
}

func (m imports) native(pkg string) (string, error) {
	if key, ok := strings.CutPrefix(pkg, logical); ok {
		to, err := m.resolve(key)
		if err != nil {
			return "", err
		}
		return path.Join(m.module, to.Dir), nil
	}
	if m.names != nil && m.local(pkg) {
		return "", fmt.Errorf("%s: physical module path %q in packaged source, use a logical target", m.at.Path, pkg)
	}
	return pkg, nil
}

func (m imports) stored(pkg string) (string, error) {
	if strings.HasPrefix(pkg, logical) {
		return "", fmt.Errorf("%s: expected a native import, got %q", m.at.Path, pkg)
	}
	if m.names == nil || !m.local(pkg) {
		return pkg, nil
	}
	dir := "."
	if pkg != m.module {
		dir = strings.TrimPrefix(pkg, m.module+"/")
	}
	if !model.SafeName(dir) && pkg != m.module {
		return "", fmt.Errorf("%s: invalid module path %q", m.at.Path, pkg)
	}
	if dir == m.at.Dir && m.at.Go != "" {
		return logical + "self", nil
	}
	name := m.names.ByDir[dir]
	if name == "" {
		return "", fmt.Errorf("%s: undeclared module import %q", m.at.Path, pkg)
	}
	return logical + name, nil
}

// Ports and failure constants use the same package identities as source.
// Copy only the mutable fields that may contain paths.
func mapPorts(ports []boundary.Port, resolve func(string) (string, error)) ([]boundary.Port, error) {
	var out []boundary.Port
	for i, p := range ports {
		if len(p.Imports)+len(p.Failures) == 0 {
			continue
		}
		if out == nil {
			out = slices.Clone(ports)
		}
		q := &out[i]
		q.Imports = maps.Clone(p.Imports)
		for _, name := range model.Keys(p.Imports) {
			pkg, err := resolve(p.Imports[name])
			if err != nil {
				return nil, fmt.Errorf("port %s: %w", p.ID, err)
			}
			q.Imports[name] = pkg
		}
		q.Failures = slices.Clone(p.Failures)
		for j, f := range p.Failures {
			if dot := strings.LastIndexByte(f.Code, '.'); dot > 0 {
				pkg, err := resolve(f.Code[:dot])
				if err != nil {
					return nil, fmt.Errorf("failure %s.%s: %w", p.ID, f.ID, err)
				}
				q.Failures[j].Code = pkg + f.Code[dot:]
			}
		}
	}
	if out == nil {
		return ports, nil
	}
	return out, nil
}

// Connected resolves ports before runtime rules or routes compare them.
func Connected(db model.Catalog, root string) (*graph.Position, error) {
	var module string
	return graph.Assemble(db, root, func(p *graph.Position) ([]boundary.Port, error) {
		if p.Packages == nil {
			return nil, nil
		}
		if module == "" {
			name, _, err := Module(db[root].Files["go.mod"])
			if err != nil {
				return nil, err
			}
			module = name
		}
		return mapPorts(p.Ports, imports{module, p, p.Packages}.native)
	})
}

// StoreFile is the inverse for native working inputs, including tests,
// newly added files and independent collaborator drafts.
func (v View) StoreFile(p *graph.Position, name string, data []byte) ([]byte, error) {
	if p.Packages == nil || !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "vendor/") {
		return data, nil
	}
	return gosyntax.RewriteImports(path.Join(p.Dir, name), data, imports{v.Module, p, p.Packages}.stored)
}

// Packing must see conditional import targets even when only the other
// supported platform has active files. Generated packages also count.
func (v View) modulePackage(p *graph.Position) bool {
	if p.Dir == "vendor" || strings.HasPrefix(p.Dir, "vendor/") {
		return false
	}
	if v.owners[p.Dir] == p.Path {
		return true
	}
	for name := range p.Files {
		if strings.HasSuffix(name, ".go") && !strings.HasPrefix(name, "vendor/") {
			return true
		}
	}
	return false
}

func (v *View) checkTargets() error {
	return v.Root.Walk(func(p *graph.Position) error {
		for _, t := range p.Targets {
			to := p.Packages.ByName[t.Name]
			if owner := v.owners[to.Dir]; !v.modulePackage(to) || owner != "" && owner != to.Path {
				return fmt.Errorf("%s target %s: %s does not own the module package at %s", p.Path, t.Name, to.Path, to.Dir)
			}
		}
		return nil
	})
}
