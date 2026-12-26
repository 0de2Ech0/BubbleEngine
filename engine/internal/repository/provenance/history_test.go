package provenance

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func sampleLedger() (Ledger, model.Catalog, string, string) {
	db := model.Catalog{}
	root := db.Put(model.Bubble{ID: "work"})
	other := db.Put(model.Bubble{ID: "work", Doc: "published only"})
	start, reviewed := strings.Repeat("1", 32), strings.Repeat("3", 32)
	return Ledger{History: []Operation{
		{Op: start, Action: "init", Ref: root, Root: root},
		{Op: strings.Repeat("2", 32), Action: "stage", Previous: root, Root: root, Ref: root},
		{Op: reviewed, Action: "review", Previous: root, Root: root, Ref: other, Target: other, Publish: true},
	}, Published: map[string]string{root: start, other: reviewed}}, db, root, other
}

func TestPublicProjection(t *testing.T) {
	s, db, root, other := sampleLedger()
	if err := s.Check(root, db); err != nil {
		t.Fatal(err)
	}
	list, err := s.Project()
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range list {
		if err := e.Validate(list[0].Op); err != nil {
			t.Fatal(err)
		}
		if i > 0 && (e.Parent != model.Digest(model.Encode(list[i-1])) || e.After != list[i-1].Op || e.Index != i+1) {
			t.Fatal("broken public chain", e)
		}
	}
	if e := list[1]; e.Action != "checkpoint" || e.Ref != root || len(e.Selections) != 0 {
		t.Fatal("staging disclosed a release", e)
	}
	if e := list[2]; e.Action != "publish" || e.Root != root || e.Ref != other || !maps.Equal(e.Selections, map[string]string{".": other}) {
		t.Fatal("lost reviewed publication", e)
	}
	last := &s.History[2]
	last.Target = root
	if _, err := s.Project(); err == nil {
		t.Fatal("accepted a different review target")
	}
	last.Publish = false
	list, err = s.Project()
	if err != nil || list[2].Action != "checkpoint" || list[2].Ref != root || len(list[2].Selections) != 0 {
		t.Fatal("private review leaked", err)
	}
	last.Action = "publish"
	last.Selections = map[string]string{".": other}
	list, err = s.Project()
	if err != nil {
		t.Fatal(err)
	}
	delete(list[2].Selections, ".")
	if last.Selections["."] != other {
		t.Fatal("projected event can change recorded selections")
	}
}

func TestTraceAndPredecessor(t *testing.T) {
	s, db, root, other := sampleLedger()
	events, err := s.Project()
	if err != nil {
		t.Fatal(err)
	}
	first, second, last := events[0], events[1], events[2]
	local := strings.Repeat("a", 32)
	receiver := Ledger{History: []Operation{{Op: local, Action: "init", Root: root, Ref: root}}, Published: map[string]string{root: local}}
	trace, err := receiver.Compare(first.Op, events[1:])
	if err == nil || !slices.Equal(trace.MissingOperations, []string{first.Op}) {
		t.Fatal("unreported gap", err, trace)
	}
	trace, err = receiver.Compare(first.Op, events)
	if err != nil || !slices.Equal(trace.NewOperations, []string{first.Op, second.Op, last.Op}) {
		t.Fatal("bad bootstrap", err, trace)
	}
	d := Delivery{Source: first.Op, Target: root, History: events, Added: []string{other}, SHA256: strings.Repeat("1", 64), Baseline: strings.Repeat("2", 64)}
	receiver, err = receiver.Append(strings.Repeat("b", 32), d, db)
	if err != nil {
		t.Fatal(err)
	}
	trace, err = receiver.Compare(first.Op, events)
	if err != nil || len(trace.NewOperations)+len(trace.Forks)+len(trace.Conflicts) != 0 {
		t.Fatal("replay should be empty", err, trace)
	}
	bad := last
	bad.Parent = model.Digest(model.Encode(first))
	if _, err = receiver.Compare(first.Op, []SourceEvent{bad}); err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatal("wrong parent accepted", err)
	}
	if _, err = receiver.Compare(first.Op, []SourceEvent{first, last}); err == nil || !strings.Contains(err.Error(), "noncontiguous") {
		t.Fatal("hole in range", err)
	}
	bad = last
	bad.Action = "publish-check"
	trace, err = receiver.Compare(first.Op, []SourceEvent{bad})
	if err == nil || !slices.Equal(trace.Conflicts, []string{last.Op}) || len(trace.Forks) != 0 {
		t.Fatal("operation conflict", err, trace)
	}
	bad.Op = strings.Repeat("4", 32)
	trace, err = receiver.Compare(first.Op, []SourceEvent{bad})
	if err != nil || !slices.Equal(trace.Forks, []Branch{{Parent: second.Op, Existing: last.Op, Incoming: bad.Op}}) || len(trace.Conflicts) != 0 {
		t.Fatal("sibling operation", err, trace)
	}
	if receiver.Deliveries[0].History[2].Op != last.Op {
		t.Fatal("comparison changed a stored event")
	}
}

func TestReceiptAnchorsOrderSiblingBranches(t *testing.T) {
	s, db, root, other := sampleLedger()
	delete(db, other)
	delete(s.Published, other)
	s.History = s.History[:2]
	events, err := s.Project()
	if err != nil {
		t.Fatal(err)
	}
	first, local := events[0], events[1]
	// Our local operation was created after the first sibling arrived.
	sibling := local
	sibling.Op = strings.Repeat("d", 32)
	s.Deliveries = []Delivery{{
		Source: first.Op, After: first.Op, Target: root, ID: strings.Repeat("c", 32),
		History: []SourceEvent{sibling}, SHA256: strings.Repeat("a", 64), Baseline: strings.Repeat("b", 64),
	}}
	incoming := local
	incoming.Op = strings.Repeat("e", 32)
	in := []SourceEvent{incoming}
	preview, err := s.Compare(first.Op, in)
	want := []Branch{{first.Op, sibling.Op, incoming.Op}, {first.Op, local.Op, incoming.Op}}
	if err != nil || !slices.Equal(preview.Forks, want) {
		t.Fatalf("receiver order: got %v, want %v, %v", preview.Forks, want, err)
	}
	d := Delivery{Source: first.Op, Target: root, History: in, Forks: preview.Forks, SHA256: strings.Repeat("c", 64), Baseline: strings.Repeat("d", 64)}
	next, err := s.Append(strings.Repeat("f", 32), d, db)
	if err != nil {
		t.Fatal("preview could not be committed", err)
	}
	slices.Reverse(next.Deliveries[1].Forks)
	if err := next.Check(root, db); err == nil {
		t.Fatal("accepted reordered fork record")
	}
}

func TestPublicationOrder(t *testing.T) {
	s, db, root, other := sampleLedger()
	if err := s.Check(other, db); err == nil {
		t.Fatal("accepted unselected head")
	}
	s.Published[other] = s.History[0].Op
	if err := s.Check(root, db); err == nil {
		t.Fatal("a later version was credited to the first operation")
	}
	s.Published[other] = s.History[2].Op
	s.History[2].Previous = other
	if err := s.Check(root, db); err == nil {
		t.Fatal("broken predecessor")
	}
}

func TestDeliveryIsNotAJointPublication(t *testing.T) {
	s, db, root, other := sampleLedger()
	newRef := db.Put(model.Bubble{ID: "library"})
	refs := []string{newRef, other}
	// The receiver has only its initial operation. Two unrelated releases
	// arrive together. Their shared receipt grants no local batch credit.
	s.History = s.History[:1]
	delete(s.Published, other)
	id := strings.Repeat("5", 32)
	d := Delivery{ID: "supplied", After: "foreign", Source: strings.Repeat("6", 32), Target: root, Added: slices.Clone(refs), SHA256: strings.Repeat("a", 64), Baseline: strings.Repeat("b", 64)}
	next, err := s.Append(id, d, db)
	if err != nil {
		t.Fatal(err)
	}
	d.Added[0] = "mutated"
	if len(s.Deliveries) != 0 || len(s.Published) != 1 || len(next.Deliveries) != 1 {
		t.Fatal("mutated base or missing receipt")
	}
	record := next.Deliveries[0]
	if record.ID != id || record.After != s.History[0].Op || !slices.Equal(refs, record.Added) || next.SameBatch(refs) {
		t.Fatal("untrusted anchor or batch", record)
	}
	if _, err := next.Append(strings.Repeat("7", 32), record, db); err == nil {
		t.Fatal("changed first introduction")
	}
	next.History = append(slices.Clone(next.History), Operation{Op: strings.Repeat("7", 32), Action: "publish", Previous: root, Root: root, Ref: newRef, Selections: map[string]string{"left": newRef, "right": other}})
	if err := next.Check(root, db); err != nil || !next.SameBatch(refs) {
		t.Fatal("lost later local batch", err)
	}
	next.Deliveries[0].After = "unknown"
	if err := next.Check(root, db); err == nil {
		t.Fatal("unanchored receipt")
	}
}
