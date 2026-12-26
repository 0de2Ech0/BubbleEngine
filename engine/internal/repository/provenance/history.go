// Package provenance checks the public history and object graph without a repository, a filesystem or a toolchain.
package provenance

import (
	"fmt"
	"maps"
	"slices"

	"example.org/bubbleengine/internal/selection/model"
)

// Operation is the input to projection. Only the release flag and target
// of a review belong here. The approval itself remains local.
type Operation struct {
	Op, Action, Previous, Root, Ref string
	Selections                      map[string]string
	Publish                         bool
	Target                          string
}

type Ledger struct {
	History    []Operation
	Published  map[string]string
	Deliveries []Delivery
}

// Trace distinguishes a new branch from a conflicting meaning for one operation.
type Trace struct {
	NewOperations     []string `json:"newOperations"`
	MissingOperations []string `json:"missingOperations,omitempty"`
	Forks             []Branch `json:"forks,omitempty"`
	Conflicts         []string `json:"conflicts,omitempty"`
}

// Circulate the public projection, never a local Event, assignment, review,
// authority digest, file path or draft. Parent commits to the preceding
// projection, including its own predecessor. Index is one-based.
type SourceEvent struct {
	Index      int               `json:"index"`
	Op         string            `json:"op"`
	After      string            `json:"after,omitempty"`
	Parent     string            `json:"parent,omitempty"`
	Previous   string            `json:"previous,omitempty"`
	Action     string            `json:"action"`
	Root       string            `json:"root"`
	Ref        string            `json:"ref"`
	Selections map[string]string `json:"selections,omitempty"`
}

type Branch struct {
	Parent   string `json:"parent"`
	Existing string `json:"existing"`
	Incoming string `json:"incoming"`
}

// Deliveries have their own ledger. After anchors the receipt to the last
// local operation without inserting any foreign operation into History.
type Delivery struct {
	ID       string        `json:"id"`
	After    string        `json:"after"`
	Source   string        `json:"source"`
	Target   string        `json:"target"`
	Baseline string        `json:"baseline"`
	SHA256   string        `json:"sha256"`
	Added    []string      `json:"added"`
	History  []SourceEvent `json:"history"`
	Forks    []Branch      `json:"forks,omitempty"`
}

func (e SourceEvent) digest() string { return model.Digest(model.Encode(e)) }
func (e SourceEvent) Refs() []string {
	refs := []string{e.Root, e.Ref}
	if e.Previous != "" {
		refs = append(refs, e.Previous)
	}
	for _, k := range model.Keys(e.Selections) {
		refs = append(refs, e.Selections[k])
	}
	return refs
}

func (s Ledger) Project() ([]SourceEvent, error) {
	if len(s.History) == 0 || len(s.History) > MaxEntries {
		return nil, fmt.Errorf("invalid history size")
	}
	var list []SourceEvent
	var last SourceEvent
	for i, h := range s.History {
		e := SourceEvent{Index: i + 1, Op: h.Op, After: last.Op, Previous: h.Previous, Root: h.Root, Ref: h.Ref, Action: h.Action, Selections: maps.Clone(h.Selections)}
		if i > 0 {
			e.Parent = last.digest()
		}
		switch e.Action {
		case "review":
			// An explicit review publication introduces an unselected root.
			// Share only the release, never the reviewer or the approval.
			if h.Publish {
				if h.Ref != h.Target || h.Root != h.Previous || len(h.Selections) != 0 {
					return nil, fmt.Errorf("invalid reviewed publication %s", h.Op)
				}
				e.Action = "publish"
				e.Selections = map[string]string{".": h.Ref}
				break
			}
			fallthrough
		case "draft", "stage", "manage", "grant", "narrow", "revoke":
			e.Action, e.Ref, e.Selections = "checkpoint", e.Root, nil
		}
		if e.Previous != last.Root {
			return nil, fmt.Errorf("broken source history at %s", e.Op)
		}
		list = append(list, e)
		last = e
	}
	return list, nil
}

func (e SourceEvent) Validate(source string) error {
	if !ValidHex(e.Op, 32) || e.Index < 1 || e.Index > MaxEntries {
		return fmt.Errorf("invalid source operation number")
	}
	for _, ref := range e.Refs() {
		if !FullReference(ref) {
			return fmt.Errorf("invalid ref %q in source operation", ref)
		}
	}
	for _, slot := range model.Keys(e.Selections) {
		if _, err := model.SplitSlot(slot); err != nil {
			return err
		}
	}
	if e.Index == 1 {
		if e.Op != source || e.After != "" || e.Parent != "" || e.Previous != "" || e.Ref != e.Root || len(e.Selections) != 0 || (e.Action != "init" && e.Action != "open" && e.Action != "import") {
			return fmt.Errorf("incorrect source origin %s", e.Op)
		}
		return nil
	}
	if e.Op == source || e.Op == e.After || !ValidHex(e.After, 32) || !ValidHex(e.Parent, 64) || e.Previous == "" {
		return fmt.Errorf("invalid predecessor of %s", e.Op)
	}
	switch e.Action {
	case "checkpoint":
		if e.Ref != e.Root || len(e.Selections) != 0 {
			return fmt.Errorf("private checkpoint contains release data")
		}
		fallthrough
	case "publish", "publish-check", "derive":
		if e.Root != e.Previous {
			return fmt.Errorf("unexpected root movement in %s", e.Action)
		}
	case "adopt", "apply", "replace", "change", "mount", "bind", "unbind", "adopt-check":
	default:
		return fmt.Errorf("unknown public action %q", e.Action)
	}
	return nil
}

type sourceIndex struct {
	byID     map[string]SourceEvent
	children map[string][]string
}

func (idx *sourceIndex) add(e SourceEvent) {
	if idx.byID == nil {
		idx.byID = map[string]SourceEvent{}
		idx.children = map[string][]string{}
	}
	idx.byID[e.Op] = e
	idx.children[e.After] = append(idx.children[e.After], e.Op)
}

// Compare reconstructs the recipient's known branches before adding a
// contiguous public history range. It never updates the ledger.
func (s Ledger) Compare(source string, events []SourceEvent) (Trace, error) {
	var t Trace
	origins := map[string]*sourceIndex{}
	if err := s.replay(origins); err != nil {
		return t, err
	}
	idx := origins[source]
	if idx == nil {
		idx = &sourceIndex{}
	}
	err := idx.trace(source, events, &t)
	return t, err
}

// A sibling operation is a fork. A second meaning for an existing operation
// number is a conflict. Neither case changes the recipient's selected head.
func (idx *sourceIndex) trace(source string, events []SourceEvent, p *Trace) error {
	if len(events) > MaxEntries {
		return fmt.Errorf("history range exceeds budget")
	}
	for i, e := range events {
		if err := e.Validate(source); err != nil {
			return err
		}
		if i > 0 && e.After != events[i-1].Op {
			return fmt.Errorf("noncontiguous source operations at %s", e.Op)
		}
		if e.Index != 1 {
			prev, ok := idx.byID[e.After]
			if !ok {
				p.MissingOperations = append(p.MissingOperations, e.After)
				return fmt.Errorf("missing source predecessor %s; deliver the earlier range first", e.After)
			}
			if prev.Index+1 != e.Index || prev.Root != e.Previous || prev.digest() != e.Parent {
				return fmt.Errorf("broken source predecessor at %s", e.Op)
			}
		}
		if old, ok := idx.byID[e.Op]; ok {
			if old.digest() != e.digest() {
				p.Conflicts = append(p.Conflicts, e.Op)
				return fmt.Errorf("conflicting operation %s", e.Op)
			}
			continue
		}
		for _, sibling := range idx.children[e.After] {
			p.Forks = append(p.Forks, Branch{e.After, sibling, e.Op})
		}
		p.NewOperations = append(p.NewOperations, e.Op)
		idx.add(e)
	}
	return nil
}

func (s Ledger) CheckDeliveries() error {
	return s.replay(map[string]*sourceIndex{})
}

// Preview and audit see siblings in the same order. A receipt anchored
// before a local operation may already introduce a child of its parent.
func (s Ledger) replay(origins map[string]*sourceIndex) error {
	if len(s.Deliveries) > MaxEntries {
		return fmt.Errorf("too many delivery receipts")
	}
	ops, err := s.Project()
	if err != nil {
		return err
	}
	local := &sourceIndex{}
	origins[ops[0].Op] = local
	seen := map[string]bool{}
	n := 0
	for _, e := range ops {
		if seen[e.Op] {
			return fmt.Errorf("operation ID conflict %s", e.Op)
		}
		seen[e.Op] = true
		if prior, ok := local.byID[e.Op]; ok && prior.digest() != e.digest() {
			return fmt.Errorf("source history conflicts with local history")
		}
		local.add(e)
		for n < len(s.Deliveries) && s.Deliveries[n].After == e.Op {
			d := s.Deliveries[n]
			if !ValidHex(d.ID, 32) || seen[d.ID] || !ValidHex(d.Source, 32) || !ValidHex(d.Baseline, 64) || !ValidHex(d.SHA256, 64) || seen[d.SHA256] || s.Published[d.Target] == "" {
				return fmt.Errorf("invalid delivery receipt %s", d.ID)
			}
			seen[d.ID], seen[d.SHA256] = true, true
			if !slices.IsSorted(d.Added) {
				return fmt.Errorf("unordered receipt references")
			}
			for i, ref := range d.Added {
				if s.Published[ref] != d.ID || i > 0 && ref == d.Added[i-1] {
					return fmt.Errorf("invalid delivery publication %s", ref)
				}
			}
			idx := origins[d.Source]
			if idx == nil {
				idx = &sourceIndex{}
				origins[d.Source] = idx
			}
			var audit Trace
			if err := idx.trace(d.Source, d.History, &audit); err != nil {
				return err
			}
			if !slices.Equal(d.Forks, audit.Forks) || len(d.Added)+len(audit.NewOperations) == 0 {
				return fmt.Errorf("inconsistent fork or empty receipt %s", d.ID)
			}
			for _, op := range d.History {
				for _, ref := range op.Refs() {
					if s.Published[ref] == "" {
						return fmt.Errorf("missing imported release %s", ref)
					}
				}
			}
			n++
		}
	}
	if n != len(s.Deliveries) {
		return fmt.Errorf("delivery missing local predecessor")
	}
	return nil
}
