package analysis

import (
	"slices"
	"strings"
)

// Explain only the impact set computed by BE. A path may start with the
// package's own test import. Further hops must be production imports.
type impact struct {
	Package string   `json:"package"`
	Path    []string `json:"path"`
	Kind    string   `json:"kind"`
	Side    string   `json:"side"`
}
type fileChange struct {
	Path      string `json:"path"`
	Owner     string `json:"owner"`
	Generated bool   `json:"generated"`
	Kind      string `json:"kind"`
}

func diffFiles(a, b snapshot) []fileChange {
	var files []fileChange
	for name, prior := range a.Files {
		next, ok := b.Files[name]
		if !ok {
			files = append(files, fileChange{name, prior.Owner, prior.Generated, "removed"})
		} else if next.SHA256 != prior.SHA256 || next.Owner != prior.Owner || next.Generated != prior.Generated {
			files = append(files, fileChange{name, next.Owner, next.Generated, "edited"})
		}
	}
	for name, next := range b.Files {
		if _, ok := a.Files[name]; !ok {
			files = append(files, fileChange{name, next.Owner, next.Generated, "added"})
		}
	}
	slices.SortFunc(files, func(a, b fileChange) int { return strings.Compare(a.Path, b.Path) })
	return files
}

func route(pkg string, units map[string]unit, direct map[string]bool, side string) impact {
	type step struct {
		to   string
		path []string
		kind string
	}
	queue := []step{{pkg, nil, "production"}}
	seen := map[string]bool{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		u, ok := units[current.to]
		if !ok || seen[current.to] {
			continue
		}
		seen[current.to] = true
		chain := append(slices.Clone(current.path), u.Owner)
		if direct[u.Owner] {
			return impact{pkg, chain, current.kind, side}
		}
		for _, to := range u.Imports {
			queue = append(queue, step{to, chain, current.kind})
		}
		if current.to == pkg {
			for _, to := range u.TestImports {
				queue = append(queue, step{to, chain, "test"})
			}
		}
	}
	return impact{}
}

func explain(v view, files []fileChange) []impact {
	if v.Previous == nil {
		return nil
	}
	old, now := v.Previous.Graph.Packages, v.Graph.Packages
	live, tests := map[string]bool{}, map[string]bool{}
	for _, c := range files {
		if strings.HasSuffix(c.Path, "_test.go") {
			tests[c.Owner] = true
		} else {
			live[c.Owner] = true
		}
	}
	var paths []impact
	for _, pkg := range v.Affected {
		before, was := old[pkg]
		after, is := now[pkg]
		h := impact{pkg, []string{after.Owner}, "inputs", "after"}
		switch {
		case !is:
			h = impact{pkg, []string{before.Owner}, "removed", "before"}
		case !was:
			h.Kind = "added"
		case live[after.Owner]:
			h.Kind = "direct"
		case tests[after.Owner]:
			h.Kind = "testFile"
		case before.Version != after.Version || before.Owner != after.Owner:
			h.Kind = "selection"
		default:
			if p := route(pkg, now, live, "after"); p.Path != nil {
				h = p
			} else if p := route(pkg, old, live, "before"); p.Path != nil {
				h = p
			}
		}
		paths = append(paths, h)
	}
	return paths
}
