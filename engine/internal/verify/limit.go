package verify

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
)

// Distinguish hand edits from repinned ancestors. The latter still appear
// in the ancestry and in impact analysis, not the collaborator's write set.
func Changed(a, b *graph.Position) string {
	if a == nil {
		return "added"
	}
	if b == nil {
		return "removed"
	}
	if a.Ref == b.Ref {
		return ""
	}
	if len(a.Slots) == 0 || len(a.Slots) != len(b.Slots) {
		return "edited"
	}
	stripped := func(p *graph.Position) string {
		asset := p.Bubble
		asset.Slots = slices.Clone(asset.Slots)
		for i := range asset.Slots {
			asset.Slots[i].Ref = ""
		}
		return model.Reference(asset)
	}
	if stripped(a) == stripped(b) {
		return "ancestor"
	}
	return "edited"
}

// Limit checks the new implementation and its tests independently. New
// hooks are edits of their owner but add obligations at their target.
func Limit(old, next emit.View, idx Index, grant policy.Grant) error {
	check := func(scope, limit string, needs []Requirement) error {
		for _, n := range needs {
			if !policy.Allows(limit, n.Kind) {
				return fmt.Errorf("%s effect limit %s: %s via %s", scope, limit, n.Kind, strings.Join(n.Via, " -> "))
			}
		}
		return nil
	}
	position := func(at string, testOnly bool) error {
		e, ok := idx.Effects[at]
		if !ok {
			return fmt.Errorf("missing effect at %s", at)
		}
		if !testOnly {
			if err := check("production", grant.Limit, e.Needs); err != nil {
				return err
			}
		}
		return check("test", grant.TestBound(), e.TestNeeds)
	}
	// A parent may change a child's native imports or generated wires
	// without editing its version. Compare active projections, including
	// the probes used by hooks. Unused logical names grant no effects.
	production, tests := map[string]bool{}, map[string]bool{}
	for name := range idx.active {
		a, b := old.Files[name], next.Files[name]
		if a.Owner == b.Owner && bytes.Equal(a.Data, b.Data) {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			tests[b.Owner] = true
		} else {
			production[b.Owner] = true
		}
	}
	return next.Root.Walk(func(p *graph.Position) error {
		prior, _ := old.Root.Find(p.Path)
		kind := Changed(prior, p)
		if kind != "edited" && kind != "added" {
			for _, h := range p.Hooks {
				if h.ProbeAt != nil && production[h.ProbeAt.Path] {
					if h.Timing == "test" {
						tests[p.Path] = true
					} else {
						production[p.Path] = true
					}
				}
			}
			if prior.Dir != p.Dir || production[p.Path] || tests[p.Path] {
				return position(p.Path, prior.Dir == p.Dir && !production[p.Path])
			}
			return nil
		}
		if err := position(p.Path, false); err != nil {
			return err
		}
		for _, b := range p.Bindings {
			if b.Timing != "test" && b.Timing != "run" || prior != nil && slices.ContainsFunc(prior.Bindings, b.Equal) {
				continue
			}
			target, err := p.Offer(b.Target)
			if err != nil {
				return err
			}
			if err := position(target.At.Path, b.Timing == "test"); err != nil {
				return err
			}
		}
		return nil
	})
}
