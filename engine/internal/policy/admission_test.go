package policy

import (
	"errors"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
	"strings"
	"testing"
)

func TestWholeRootReportsLostNestedRequirementsByPosition(t *testing.T) {
	db, shop := fixture.Minimal()
	prior := db.Put(shop)
	shop.Bindings = []model.Binding{{ID: "promise", Timing: "test", Target: "north.Quote", Check: "equal/1", Input: 25, Want: 5}}
	guarded := db.Put(shop)
	plan := func(east string) Plan {
		t.Helper()
		slots := []model.Slot{{ID: "west", Ref: guarded}}
		if east != "" {
			slots = append(slots, model.Slot{ID: "east", Ref: east})
		}
		root, err := graph.Expand(db, db.Put(model.Bubble{ID: "mall", Slots: slots}))
		if err != nil {
			t.Fatal(err)
		}
		p, err := Attach(db, root)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	current := plan(guarded)
	shop.Bindings = append([]model.Binding(nil), shop.Bindings...)
	shop.Bindings[0].Want++
	for _, ref := range []string{prior, "", db.Put(shop)} {
		next := plan(ref)
		a := NewAdmission(current, next.Root, map[string]string{".": next.Root.Ref})
		err := a.Check("before", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "east/promise on north.Quote") || strings.Contains(err.Error(), "west/") {
			t.Errorf("whole-root switch to %q: %v", ref, err)
		}
	}
	// A local switch must not silently drop the same downstream promise.
	for _, ref := range []string{prior, "", db.Put(shop)} {
		next := plan(ref)
		a := NewAdmission(current, next.Root, map[string]string{"east": ref})
		if err := a.Check("before", nil, nil); err == nil || len(a.Lost) != 1 || a.Lost[0] != "east/promise on north.Quote" {
			t.Fatalf("consumer lost during a subtree switch to %q: %+v", ref, a)
		}
	}
	// A proposal can remove the exact promise at its holder.
	rule := db[guarded].Bindings[0]
	edit := model.Edit{At: "east", Binding: &model.Delta[model.Binding]{Before: &rule}}
	explicit := NewAdmission(current, plan(prior).Root, map[string]string{"east": prior}, edit)
	if err := explicit.Check("before", nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorCheckTravelsWithTheProvider(t *testing.T) {
	db, shop := fixture.Minimal()
	plain := shop.Slots[0].Ref
	checked := db[plain]
	checked.Bindings = []model.Binding{{ID: "own", Target: "self.Quote", Timing: "test", Check: "equal/1"}}
	shop.Slots[0].Ref = db.Put(checked)
	before, err := graph.Expand(db, db.Put(shop))
	if err != nil {
		t.Fatal(err)
	}
	old, err := Attach(db, before)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := db.Select(before.Ref, "north", plain)
	if err != nil {
		t.Fatal(err)
	}
	next, err := graph.Expand(db, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewAdmission(old, next, map[string]string{"north": plain}).Check("before", nil, nil); err != nil {
		t.Fatalf("a provider's own check travels with its version: %v", err)
	}
}

func TestOneDecisionAtTheCommonOwner(t *testing.T) {
	db, b := fixture.Minimal()
	b.Bindings = []model.Binding{
		{ID: "known", Timing: "adopt", Target: "north,rate", Phase: "before", Check: "published/1"},
		{ID: "together", Timing: "adopt", Target: "north,rate", Phase: "after", Check: "same_batch/1"},
		{ID: "annotate", Timing: "adopt", Target: "north,rate", Phase: "on_failure", Check: "cause/1"},
	}
	root := db.Put(b)
	p, err := graph.Expand(db, root)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Attach(db, p)
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]string{"north": p.Slots[0].Ref, "rate": p.Slots[1].Ref}
	a := NewAdmission(plan, p, selected)
	if err := a.Check("before", func(string) bool { return true }, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Check("after", nil, func([]string) bool { return false }); err == nil || !strings.Contains(err.Error(), "together") {
		t.Fatal(err)
	}
	cause := errors.New("original cause")
	if got := a.Failed(cause); !errors.Is(got, cause) || !strings.Contains(got.Error(), "annotate") {
		t.Fatal(got)
	}
	if len(a.Trace) != 3 || a.Trace[1].Owner != "." || len(a.Trace[1].Targets) != 2 {
		t.Fatal(a)
	}
	single := NewAdmission(plan, p, map[string]string{"north": selected["north"]})
	if err := single.Check("after", nil, func([]string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	b.Bindings[1].Target = "north,invalid"
	p, _ = graph.Expand(db, db.Put(b))
	if _, err := Attach(db, p); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatal(err)
	}
}
