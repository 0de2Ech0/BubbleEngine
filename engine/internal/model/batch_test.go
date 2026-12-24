package model

import (
	"strings"
	"testing"
)

func TestJointChoicesAreIndependentOfArgumentOrder(t *testing.T) {
	db := Catalog{}
	first := db.Put(Bubble{ID: "x"})
	second := db.Put(Bubble{ID: "x", Doc: "revised"})
	parent := db.Put(Bubble{ID: "pair", Slots: []Slot{{ID: "item", Ref: first}}})
	root := db.Put(Bubble{ID: "project", Slots: []Slot{{ID: "a", Ref: parent}, {ID: "b", Ref: parent}}})
	next, err := db.SelectMany(root, map[string]string{"a/item": second, "b/item": second})
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"a/item", "b/item"} {
		prior, _ := db.At(root, at)
		actual, _ := db.At(next, at)
		if prior != first || actual != second {
			t.Fatal(at, prior, actual)
		}
	}
	for _, set := range []map[string]string{{".": root, "a": parent}, {"a": parent, "a/item": second}} {
		if _, err := db.SelectMany(root, set); err == nil || !strings.Contains(err.Error(), "overlap") {
			t.Fatal(set, err)
		}
	}
}

func TestProviderIdentityOnlyChangesAtAnOpenPosition(t *testing.T) {
	db := Catalog{}
	current := db.Put(Bubble{ID: "standard"})
	alt := db.Put(Bubble{ID: "custom", DerivedFrom: current})
	base := db.Put(Bubble{ID: "shop", Slots: []Slot{{ID: "north", Ref: current, Open: true}, {ID: "south", Ref: current}}})
	if _, err := db.Select(base, "north", alt); err == nil {
		t.Fatal("ordinary adoption switched identities")
	}
	if _, err := db.Replace(base, "south", alt); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatal(err)
	}
	next, err := db.Replace(base, "north", alt)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := db.At(next, "north"); got != alt || db[got].DerivedFrom != current {
		t.Fatal("untraceable fork")
	}
	if got, _ := db.At(next, "south"); got != current {
		t.Fatal("escaped target")
	}
}
