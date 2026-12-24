package verify

import (
	"fmt"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/model"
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
	return next.Root.Walk(func(p *graph.Position) error {
		prior, _ := old.Root.Find(p.Path)
		kind := Changed(prior, p)
		if kind != "edited" && kind != "added" {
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
