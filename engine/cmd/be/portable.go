package main

import (
	"bytes"
	"fmt"
	"path"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
)

// Verify that a published pair is precisely one packing step apart.
// A changed consumer-owned observation cannot ride on a root selection.
// Expose each such binding and every enclosing owner in a normal proposal.
func portablePlan(r *store.Repo, v emit.View, ref string) ([]model.Edit, error) {
	if _, err := r.Load(ref); err != nil {
		return nil, err
	}
	next, err := emit.Render(r.DB, ref)
	if err != nil {
		return nil, err
	}
	base, packed := v, ref
	if len(v.Root.Targets) > 0 {
		base, packed = next, v.Root.Ref
	}
	want, err := emit.Pack(r.DB, base)
	if err != nil {
		return nil, err
	}
	if want != packed {
		return nil, fmt.Errorf("not the exact portable version of this selection")
	}
	expand := map[string]bool{}
	err = v.Root.Walk(func(p *graph.Position) error {
		n, err := next.Root.Find(p.Path)
		if err != nil {
			return err
		}
		for i, b := range p.Bindings {
			if b.Probe != "" && !strings.HasPrefix(b.Target, "self.") && b.Probe != n.Bindings[i].Probe {
				for parent := p.Path; !expand[parent]; parent = path.Dir(parent) {
					expand[parent] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var edits []model.Edit
	var visit func(*graph.Position, *graph.Position)
	visit = func(a, b *graph.Position) {
		if a.Ref == b.Ref {
			return
		}
		if !expand[a.Path] {
			edits = append(edits, model.Edit{At: a.Path, From: a.Ref, Select: b.Ref})
			return
		}
		for _, t := range a.Targets {
			edits = append(edits, model.Edit{At: a.Path, From: a.Ref, Target: &model.Delta[model.Target]{Before: &t}})
		}
		for _, t := range b.Targets {
			edits = append(edits, model.Edit{At: a.Path, From: a.Ref, Target: &model.Delta[model.Target]{After: &t}})
		}
		for i, port := range a.Ports {
			if !bytes.Equal(model.Encode(port), model.Encode(b.Ports[i])) {
				edits = append(edits, model.Edit{At: a.Path, From: a.Ref, PortPaths: &model.Delta[boundary.Port]{Before: &port, After: &b.Ports[i]}})
			}
		}
		for i, rule := range a.Bindings {
			if !rule.Equal(b.Bindings[i]) {
				edits = append(edits, model.Edit{At: a.Path, From: a.Ref, Binding: &model.Delta[model.Binding]{Before: &rule, After: &b.Bindings[i]}})
			}
		}
		for _, s := range a.Slots {
			visit(a.Children[s.ID], b.Children[s.ID])
		}
	}
	visit(v.Root, next.Root)
	return edits, nil
}
