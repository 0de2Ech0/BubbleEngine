package policy

import (
	"fmt"
	"path"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// Capabilities can narrow down the tree, never widen. Reject a call cycle
// even if a particular example would not reach it.
func capabilities(root *graph.Position) error {
	calls := map[string][]string{}
	err := root.Walk(func(p *graph.Position) error {
		if p.Effect == "report" {
			return fmt.Errorf("%s: a verifier cannot request report output", p.Path)
		}
		if p.Effect == "read" && p.Read == "" {
			return fmt.Errorf("%s: inconsistent read declaration", p.Path)
		}
		if p.Read != "" {
			if !model.SafeName(p.Read) || path.Base(p.Read) != p.Read || path.Ext(p.Read) != ".txt" {
				return fmt.Errorf("%s: unsupported read %q (one local .txt file only)", p.Path, p.Read)
			}
			if p.Go != "" {
				if _, ok := p.Files[p.Read]; !ok {
					return fmt.Errorf("%s: required file %s is absent", p.Path, p.Read)
				}
			}
		}
		for _, s := range p.Slots {
			child := p.Children[s.ID]
			if child.Read != "" && child.Read != p.Read {
				return fmt.Errorf("%s: child read %q exceeds parent permission %q", child.Path, child.Read, p.Read)
			}
		}
		for _, port := range p.Ports {
			at := p.Path + "." + port.ID
			if port.Dir == "verify" && (p != root || port.ID != "Verify") {
				return fmt.Errorf("%s: verification re-entry", at)
			}
			if target := p.Routes[port.ID]; target.At != nil {
				calls[at] = append(calls[at], target.At.Path+"."+target.Port.ID)
			} else if p.Go != "" && port.Dir != "need" {
				for _, need := range p.Ports {
					if need.Dir == "need" {
						calls[at] = append(calls[at], p.Path+"."+need.ID)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return noReentry(calls)
}

func noReentry(calls map[string][]string) error {
	open, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(at string) error {
		if open[at] {
			return fmt.Errorf("verification re-entry at %s", at)
		}
		if done[at] {
			return nil
		}
		open[at] = true
		for _, callee := range calls[at] {
			if err := visit(callee); err != nil {
				return fmt.Errorf("%s calls %w", at, err)
			}
		}
		delete(open, at)
		done[at] = true
		return nil
	}
	for _, name := range model.Keys(calls) {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}
