package provenance

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
)

// Access grants each reference explicitly. A parent never implicitly
// authorizes a previously undisclosed dependency.
type Access struct {
	All, Empty bool
	Refs       []string
}

func (a Access) Resolve(published map[string]string, emptyAllowed bool) (map[string]bool, error) {
	if a.All && a.Empty || (a.All || a.Empty) == (len(a.Refs) > 0) || a.Empty && !emptyAllowed {
		return nil, fmt.Errorf("choose exactly one explicit sharing scope")
	}
	refs := a.Refs
	if a.All {
		refs = model.Keys(published)
	}
	result := map[string]bool{}
	for _, ref := range refs {
		if !FullReference(ref) || published[ref] == "" || result[ref] {
			return nil, fmt.Errorf("unknown or repeated authorization %q", ref)
		}
		result[ref] = true
	}
	return result, nil
}

// Difference is the exact authorized destination-relative closure.
type Difference struct {
	Requires []string       `json:"requires"`
	Objects  []ObjectRecord `json:"objects"`
}
type Changes struct {
	New     []string `json:"new"`
	Reused  []string `json:"reused"`
	Missing []string `json:"missing,omitempty"`
	Extra   []string `json:"extra,omitempty"`
}
type Selection struct {
	Target  string
	History []SourceEvent
}

// An exact set in wire order is required for every binary search below.
func checkKnown(known []string) error {
	if len(known) > MaxEntries {
		return fmt.Errorf("baseline exceeds budget")
	}
	for i, ref := range known {
		if !FullReference(ref) || i > 0 && ref <= known[i-1] {
			return fmt.Errorf("invalid or duplicate baseline reference %s", ref)
		}
	}
	return nil
}

// Walk only target and event closures. Missing refs are data for the caller
// so a failed preview can be repaired without guessing a package order.
func (m Selection) closure(db model.Catalog) (map[string]bool, []string, error) {
	seen := map[string]bool{}
	missing := map[string]bool{}
	queue := []string{m.Target}
	for _, e := range m.History {
		queue = append(queue, e.Refs()...)
	}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if seen[ref] {
			continue
		}
		if len(seen) >= MaxEntries || !FullReference(ref) {
			return nil, nil, fmt.Errorf("invalid or oversized closure at %s", ref)
		}
		seen[ref] = true
		b, ok := db[ref]
		if !ok {
			missing[ref] = true
			continue
		}
		queue = append(queue, b.Dependencies()...)
	}
	return seen, model.Keys(missing), nil
}

// Plan computes the sender's authorized manifest and corresponding bytes.
// The caller inspects full gaps even when the plan is refused.
func (s Selection) Plan(db model.Catalog, known []string, allowed map[string]bool) (Difference, model.Catalog, []string, []string, error) {
	if err := checkKnown(known); err != nil {
		return Difference{}, nil, nil, nil, err
	}
	var m Difference
	var unauthorized []string
	send := model.Catalog{}
	refs, missing, err := s.closure(db)
	if err != nil {
		return Difference{}, nil, missing, unauthorized, err
	}
	if len(missing) > 0 {
		return Difference{}, nil, missing, unauthorized, fmt.Errorf("unpublished releases %s", strings.Join(missing, ", "))
	}
	for _, ref := range model.Keys(refs) {
		if !allowed[ref] {
			unauthorized = append(unauthorized, ref)
			continue
		}
		if _, ok := slices.BinarySearch(known, ref); ok {
			m.Requires = append(m.Requires, ref)
			continue
		}
		send[ref] = db[ref]
		item, err := DescribeObject(ref, db[ref])
		if err != nil {
			return Difference{}, nil, missing, unauthorized, err
		}
		m.Objects = append(m.Objects, item)
	}
	if len(unauthorized) > 0 {
		return Difference{}, nil, missing, unauthorized, fmt.Errorf("sharing scope excludes %s", strings.Join(unauthorized, ", "))
	}

	return m, send, nil, nil, nil
}

// Verify re-derives the declared difference at the recipient. Work on
// a separate catalog so partial evaluation cannot expose new objects.
func (s Selection) Verify(m Difference, objects model.Catalog, known []string, stored model.Catalog) (model.Catalog, Changes, error) {
	if err := checkKnown(known); err != nil {
		return nil, Changes{}, err
	}
	db := make(model.Catalog, len(stored)+len(objects))
	maps.Copy(db, stored)
	var p Changes
	err := s.verify(m, objects, known, db, &p)
	if err != nil {
		return nil, p, err
	}
	return db, p, nil
}

// Check the exact authorized difference. In particular an undisclosed local
// object cannot silently substitute for missing transfer bytes.
func (s Selection) verify(m Difference, objects model.Catalog, known []string, db model.Catalog, p *Changes) error {
	claimed := map[string]bool{}
	for i, item := range m.Objects {
		if !FullReference(item.Ref) || i > 0 && item.Ref <= m.Objects[i-1].Ref {
			return fmt.Errorf("invalid or repeated object manifest entry")
		}
		claimed[item.Ref] = true
		obj, ok := objects[item.Ref]
		if !ok {
			p.Missing = append(p.Missing, item.Ref)
			continue
		}
		actual, err := DescribeObject(item.Ref, obj)
		if err != nil {
			return err
		}
		if !bytes.Equal(model.Encode(item), model.Encode(actual)) {
			return fmt.Errorf("file or dependency manifest mismatch for %s", item.Ref)
		}
		if _, held := db[item.Ref]; held {
			p.Reused = append(p.Reused, item.Ref)
		} else {
			p.New = append(p.New, item.Ref)
		}
		db[item.Ref] = obj
	}
	for _, ref := range model.Keys(objects) {
		if !claimed[ref] {
			p.Extra = append(p.Extra, ref)
		}
	}
	for i, ref := range m.Requires {
		if !FullReference(ref) || claimed[ref] || i > 0 && ref <= m.Requires[i-1] {
			return fmt.Errorf("invalid or duplicate prerequisite %s", ref)
		}
		if _, ok := slices.BinarySearch(known, ref); !ok {
			return fmt.Errorf("prerequisite outside baseline: %s", ref)
		}
		if _, ok := db[ref]; !ok {
			p.Missing = append(p.Missing, ref)
		}
		p.Reused = append(p.Reused, ref)
		claimed[ref] = true
	}
	if len(p.Missing)+len(p.Extra) != 0 {
		return fmt.Errorf("missing or extra transfer objects")
	}
	needed, missing, err := s.closure(db)
	if err != nil {
		return err
	}
	p.Missing = missing
	for _, ref := range model.Keys(needed) {
		if !claimed[ref] {
			p.Missing = append(p.Missing, ref)
			continue
		}
		_, known := slices.BinarySearch(known, ref)
		if _, sent := objects[ref]; known == sent {
			return fmt.Errorf("wrong baseline difference for %s", ref)
		}
	}
	for _, ref := range model.Keys(claimed) {
		if !needed[ref] {
			p.Extra = append(p.Extra, ref)
		}
	}
	slices.Sort(p.Missing)
	p.Missing = slices.Compact(p.Missing)
	slices.Sort(p.Reused)
	if len(p.Missing)+len(p.Extra) > 0 {
		return fmt.Errorf("closure has missing or unrelated objects")
	}
	if _, err = ValidateCatalog(db); err != nil {
		return err
	}
	return nil
}
