package model

import (
	"bytes"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/boundary"
)

// Proposals describe exact resource edits, never program names or a grant.
// Before/after absence means insert/delete. "from" pins the whole owner.
type Proposal struct {
	Version   int    `json:"version"`
	Base      string `json:"base"`
	Head      string `json:"head"`
	Authority string `json:"authority"`
	Scope     string `json:"scope"`
	Edits     []Edit `json:"edits"`
}

type Edit struct {
	At        string                `json:"at"`
	From      string                `json:"from"`
	Select    string                `json:"select,omitempty"`
	Replace   bool                  `json:"replace,omitempty"`
	Slot      *Delta[Slot]          `json:"slot,omitempty"`
	Binding   *Delta[Binding]       `json:"binding,omitempty"`
	Link      *Delta[Link]          `json:"link,omitempty"`
	File      *FileEdit             `json:"file,omitempty"`
	Target    *Delta[Target]        `json:"target,omitempty"`
	PortPaths *Delta[boundary.Port] `json:"portPaths,omitempty"`
}
type Delta[T any] struct {
	Before *T `json:"before,omitempty"`
	After  *T `json:"after,omitempty"`
}
type FileEdit struct {
	Name   string  `json:"name"`
	Hash   string  `json:"hash"`
	Data   *[]byte `json:"data,omitempty"`
	Delete bool    `json:"delete,omitempty"`
}

func (e Edit) References() []string {
	var refs []string
	if e.Select != "" {
		refs = append(refs, e.Select)
	}
	if e.Slot != nil && e.Slot.After != nil {
		refs = append(refs, e.Slot.After.Ref)
	}
	if e.Binding != nil && e.Binding.After != nil {
		refs = append(refs, (Bubble{Bindings: []Binding{*e.Binding.After}}).Dependencies()...)
	}
	return refs
}

func (d Delta[T]) change(list *[]T, key func(T) string) (string, error) {
	value := d.After
	if value == nil {
		value = d.Before
	}
	if value == nil {
		return "", fmt.Errorf("empty item")
	}
	name := key(*value)
	if name == "" || d.Before != nil && key(*d.Before) != name {
		return "", fmt.Errorf("use separate edits to rename %s", name)
	}
	i := slices.IndexFunc(*list, func(x T) bool { return key(x) == name })
	if d.Before == nil && i >= 0 || d.Before != nil && (i < 0 || !bytes.Equal(Encode((*list)[i]), Encode(d.Before))) {
		return name, fmt.Errorf("%s: previous value changed", name)
	}
	if bytes.Equal(Encode(d.Before), Encode(d.After)) {
		return "", fmt.Errorf("%s: no change", name)
	}
	next := slices.Clone(*list)
	switch {
	case d.After == nil:
		next = slices.Delete(next, i, i+1)
	case i < 0:
		next = append(next, *d.After)
	default:
		next[i] = *d.After
	}
	*list = next
	return name, nil
}

func (f *FileEdit) change(b *Bubble) error {
	name := f.Name
	if !SafeName(name) || strings.HasPrefix(path.Base(name), "zz_bubble") || f.Delete == (f.Data != nil) {
		return fmt.Errorf("invalid file edit %q", name)
	}
	data, ok := b.Files[name]
	hash := "-"
	if ok {
		hash = Digest(data)
	}
	if hash != f.Hash {
		return fmt.Errorf("previous hash changed for %s", name)
	}
	if !ok && f.Delete || ok && !f.Delete && bytes.Equal(data, *f.Data) {
		return fmt.Errorf("no change for %s", name)
	}
	b.Files = maps.Clone(b.Files)
	if f.Delete {
		delete(b.Files, name)
	} else {
		if b.Files == nil {
			b.Files = map[string][]byte{}
		}
		b.Files[name] = *f.Data
	}
	return nil
}

// Compose is pure except for interning unreachable objects. It never performs
// a release. All edits refer to the same starting graph.
func (db Catalog) Compose(p Proposal) (string, map[string]string, error) {
	if p.Version != 1 || len(p.Edits) == 0 {
		return "", nil, fmt.Errorf("unsupported version or empty proposal")
	}
	if _, err := SplitSlot(p.Scope); err != nil {
		return "", nil, err
	}
	touched := map[string]string{}
	claims := map[[3]string]bool{}
	exclusive := map[string]int{}
	edited := map[string]Bubble{}
	for i, e := range p.Edits {
		if p.Scope != "." && e.At != p.Scope && !strings.HasPrefix(e.At, p.Scope+"/") {
			return "", nil, fmt.Errorf("edit %d: %s outside scope %s", i, e.At, p.Scope)
		}
		prior, err := db.At(p.Base, e.At)
		if err != nil {
			return "", nil, err
		}
		if prior != e.From {
			return "", nil, fmt.Errorf("%s: previous version changed", e.At)
		}
		b, ok := edited[e.At]
		if !ok {
			b = db[prior]
		}
		actions := 0
		for _, chosen := range []bool{e.Select != "", e.Slot != nil, e.Binding != nil, e.Link != nil, e.File != nil, e.Target != nil, e.PortPaths != nil} {
			if chosen {
				actions++
			}
		}
		if actions != 1 || e.Replace && e.Select == "" {
			return "", nil, fmt.Errorf("edit %d: expected exactly one action", i)
		}
		var kind, key string
		switch {
		case e.Select != "":
			kind = "select"
			if prior == e.Select {
				return "", nil, fmt.Errorf("%s: no selection change", e.At)
			}
			err = db.checkChoice(p.Base, e.At, e.Select, e.Replace)
			exclusive[e.At] = i
		case e.Slot != nil:
			kind = "slot"
			if a, b := e.Slot.Before, e.Slot.After; a != nil && b != nil && a.Ref != b.Ref {
				return "", nil, fmt.Errorf("use select to replace a fixed version")
			}
			key, err = e.Slot.change(&b.Slots, func(s Slot) string { return s.ID })
			// Directory-only edits preserve the selected child and its
			// authority. Its own directory edits may travel in this batch.
			if a, b := e.Slot.Before, e.Slot.After; a == nil || b == nil || a.Open != b.Open {
				exclusive[path.Join(e.At, key)] = i
			}
		case e.Target != nil:
			kind = "target"
			key, err = e.Target.change(&b.Targets, func(t Target) string { return t.Name })
		case e.PortPaths != nil:
			// A packing proposal may change the spelling of package names
			// only. The adapter must verify identical resolved declarations.
			kind = "portPaths"
			if e.PortPaths.Before == nil || e.PortPaths.After == nil {
				return "", nil, fmt.Errorf("%s: portPaths requires an existing declaration", e.At)
			}
			key, err = e.PortPaths.change(&b.Ports, func(port boundary.Port) string { return port.ID })
		case e.Binding != nil:
			kind = "binding"
			key, err = e.Binding.change(&b.Bindings, func(s Binding) string { return s.ID })
		case e.Link != nil:
			kind = "link"
			key, err = e.Link.change(&b.Links, func(s Link) string { return s.Need })
		case e.File != nil:
			kind, key = "file", e.File.Name
			err = e.File.change(&b)
		}
		id := [3]string{e.At, kind, key}
		if claims[id] {
			return "", nil, fmt.Errorf("duplicate %s edit at %s/%s", kind, e.At, key)
		}
		if err != nil {
			return "", nil, fmt.Errorf("%s %s: %w", e.At, kind, err)
		}
		claims[id] = true
		if e.Select == "" {
			edited[e.At] = b
		}
		touched[e.At] = e.Select
	}
	for _, cut := range Keys(exclusive) {
		for i, e := range p.Edits {
			if exclusive[cut] != i && (cut == "." || cut == e.At || strings.HasPrefix(e.At, cut+"/")) {
				return "", nil, fmt.Errorf("overlapping change at %s", e.At)
			}
		}
	}
	root, err := db.rebuild(p.Base, edited, touched)
	if err != nil {
		return "", nil, err
	}
	if root == p.Base {
		return "", nil, fmt.Errorf("empty result")
	}
	return root, touched, nil
}
