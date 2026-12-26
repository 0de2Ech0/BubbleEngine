package main

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// An explicit default must yield the same slot bytes as the implicit one.
func slotDir(id, dir string) string {
	if dir == id {
		return ""
	}
	return dir
}

// Both operations expand to ordinary, reviewable before/after edits.
// No source bytes, consumer obligations or authority move implicitly.
func planMove(p *model.Proposal, root *graph.Position, op, arg string) error {
	if root.Packages == nil {
		return fmt.Errorf("%s requires a packed root: publish . --portable, preview and adopt the published version first", op)
	}
	at, value, ok := strings.Cut(arg, "=")
	if _, err := model.SplitSlot(at); err != nil || at == "." || !ok || value == "" {
		return fmt.Errorf("%s requires an existing non-root slot and a destination", op)
	}
	from, err := root.Find(path.Dir(at))
	if err != nil {
		return err
	}
	i := slices.IndexFunc(from.Slots, func(s model.Slot) bool { return s.ID == path.Base(at) })
	if i < 0 {
		return fmt.Errorf("unknown slot %q", at)
	}
	old := from.Slots[i]
	next := old
	add := func(owner *graph.Position, before, after *model.Slot) {
		p.Edits = append(p.Edits, model.Edit{At: owner.Path, From: owner.Ref, Slot: &model.Delta[model.Slot]{Before: before, After: after}})
	}
	if op == "--move" {
		if value != "." && !model.SafeName(value) {
			return fmt.Errorf("%s: unsafe directory %q", at, value)
		}
		next.Dir = slotDir(next.ID, value)
		add(from, &old, &next)
		return nil
	}
	dest, dir, explicit := strings.Cut(value, ":")
	if _, err := model.SplitSlot(dest); err != nil || dest == "." || dest == at || strings.HasPrefix(dest, at+"/") {
		return fmt.Errorf("%s: invalid relocation to %q", at, dest)
	}
	to, err := root.Find(path.Dir(dest))
	if err != nil {
		return err
	}
	next.ID = path.Base(dest)
	if to.Go != "" || to.Children[next.ID] != nil {
		return fmt.Errorf("%s: need a free slot in a composite", dest)
	}
	if explicit {
		if dir != "." && !model.SafeName(dir) {
			return fmt.Errorf("%s: unsafe directory %q", dest, dir)
		}
		next.Dir = dir
	}
	next.Dir = slotDir(next.ID, next.Dir)
	add(from, &old, nil)
	add(to, nil, &next)
	// A rename can retain an existing local wire. A new assembly boundary
	// requires the caller to supply its own links and consumer decisions.
	if from == to {
		rename := func(end string) string {
			if port, ok := strings.CutPrefix(end, old.ID+"."); ok {
				return next.ID + "." + port
			}
			return end
		}
		for _, link := range from.Links {
			after := model.Link{Need: rename(link.Need), Give: rename(link.Give)}
			if after == link {
				continue
			}
			edit := func(a, b *model.Link) {
				p.Edits = append(p.Edits, model.Edit{At: from.Path, From: from.Ref, Link: &model.Delta[model.Link]{Before: a, After: b}})
			}
			if link.Need == after.Need {
				edit(&link, &after)
			} else {
				edit(&link, nil)
				edit(nil, &after)
			}
		}
	}
	for holder := from; ; {
		for _, target := range holder.Targets {
			full := path.Join(holder.Path, target.Slot)
			if full != at && !strings.HasPrefix(full, at+"/") {
				continue
			}
			updated := target
			updated.Slot = dest + strings.TrimPrefix(full, at)
			if holder.Path != "." {
				local, ok := strings.CutPrefix(updated.Slot, holder.Path+"/")
				if !ok {
					return fmt.Errorf("%s: target %s would leave its declaring boundary", holder.Path, target.Name)
				}
				updated.Slot = local
			}
			p.Edits = append(p.Edits, model.Edit{At: holder.Path, From: holder.Ref, Target: &model.Delta[model.Target]{Before: &target, After: &updated}})
		}
		if holder == root {
			break
		}
		holder, _ = root.Find(path.Dir(holder.Path))
	}
	return nil
}
