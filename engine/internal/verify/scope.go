package verify

import (
	"fmt"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/model"
)

// A fixed helper is selected as a whole, including a composite verifier's
// private children. Business positions keep their individual identities.
func scopeOwner(owner string) string {
	if strings.HasPrefix(owner, "@") {
		root, _, _ := strings.Cut(owner, "/")
		return root
	}
	return owner
}

func testScope(view emit.View, idx Index, o Options) (func(*Unit) bool, error) {
	if !o.Quick {
		var targets []string
		for _, at := range o.Scope {
			list, err := Targets(view, at)
			if err != nil {
				return nil, err
			}
			targets = append(targets, list...)
		}
		return func(u *Unit) bool { return matches(u.Dir, targets) }, nil
	}
	if len(o.Scope) != 1 || o.Scope[0] == "." {
		return nil, fmt.Errorf("--quick requires --at with a non-root position")
	}
	node, err := view.Root.Find(o.Scope[0])
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	var queue []string
	add := func(owner string) {
		key := scopeOwner(owner)
		if !selected[key] {
			selected[key] = true
			queue = append(queue, key)
		}
	}
	// Hooks belong to occurrences. This includes duties attached by an
	// ancestor, even when a sibling selects the same asset.
	_ = node.Walk(func(p *graph.Position) error {
		add(p.Path)
		for _, h := range p.Hooks {
			if h.ProbeAt != nil {
				add(h.ProbeAt.Path)
			}
			if h.Checker != nil {
				add(h.Checker.Path)
			}
		}
		return nil
	})
	// Also follow helpers used through generated imports or dependencies.
	// Importing ordinary production code does not select that package's tests.
	groups := map[string][]*Unit{}
	for _, u := range idx.Units {
		owner := scopeOwner(u.Owner)
		groups[owner] = append(groups[owner], u)
	}
	for len(queue) > 0 {
		owner := queue[0]
		queue = queue[1:]
		for _, u := range groups[owner] {
			for _, dep := range u.Closure {
				if target := idx.Units[dep]; target != nil && strings.HasPrefix(target.Owner, "@") {
					add(target.Owner)
				}
			}
		}
	}
	return func(u *Unit) bool { return selected[scopeOwner(u.Owner)] }, nil
}

func Targets(view emit.View, at string) ([]string, error) {
	node, err := view.Root.Find(at)
	if err != nil {
		return nil, err
	}
	target := "./..."
	if node.Dir == "." && node.Go != "" && at != "." {
		target = "."
	} else if node.Dir != "." {
		target = "./" + node.Dir
		if node.Go == "" {
			target += "/..."
		}
	}
	args := []string{target}
	if target != "./..." {
		for _, ref := range model.Keys(view.Probes) {
			args = append(args, "./"+view.Probes[ref].Dir)
		}
		for _, ref := range model.Keys(view.Checkers) {
			args = append(args, "./"+view.Checkers[ref].Dir+"/...")
		}
	}
	return args, nil
}
