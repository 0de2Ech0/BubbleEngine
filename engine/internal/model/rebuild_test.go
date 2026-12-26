package model

import (
	"slices"
	"testing"
)

func TestBatchBuildsEachChangedAncestorOnce(t *testing.T) {
	db := Catalog{}
	a := db.Put(Bubble{ID: "a"})
	b := db.Put(Bubble{ID: "b"})
	group := db.Put(Bubble{ID: "group", Slots: []Slot{{ID: "a", Ref: a}, {ID: "b", Ref: b}}})
	root := db.Put(Bubble{ID: "project", Slots: []Slot{{ID: "left", Ref: group}, {ID: "right", Ref: group}}})
	n := len(db)
	p := Proposal{Version: 1, Scope: ".", Base: root}
	for _, slot := range db[group].Slots {
		moved := slot
		moved.Dir = "new/" + slot.ID
		p.Edits = append(p.Edits, Edit{At: "left", From: group, Slot: &Delta[Slot]{Before: &slot, After: &moved}})
	}
	next, changed, err := db.Compose(p)
	if err != nil || len(changed) != 1 || changed["left"] == group || len(db) != n+2 {
		t.Fatalf("want one changed group and its parent only, created %d objects, edits %v: %v", len(db)-n, changed, err)
	}
	if db[next].Slots[1].Ref != group || Reference(db[group]) != group || Reference(db[root]) != root {
		t.Fatal("sibling or original pins changed")
	}
	slices.Reverse(p.Edits)
	if second, _, err := db.Compose(p); err != nil || second != next {
		t.Fatal("order changed a directory edit", second, err)
	}
	other := db.Put(Bubble{ID: "a", Doc: "new"})
	n = len(db)
	selected, err := db.SelectMany(root, map[string]string{"left/a": other, "right/a": other})
	if err != nil || len(db) != n+2 || db[selected].Slots[0].Ref != db[selected].Slots[1].Ref {
		t.Fatalf("expected one deduplicated selection and its parent, created %d: %v", len(db)-n, err)
	}
}
