package model

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
)

func TestFixedChoiceOnlyChangesSelectedAncestry(t *testing.T) {
	db := Catalog{}
	fee := Bubble{ID: "shipping", Go: "shipping", Doc: "plain", Ports: []boundary.Port{{ID: "Quote", Dir: "give", Sig: "func(int) (int, error)"}}}
	old := db.Put(fee)
	region := db.Put(Bubble{ID: "region", Slots: []Slot{{ID: "policy", Ref: old}}})
	shop := db.Put(Bubble{ID: "shop", Slots: []Slot{{ID: "north", Ref: region}, {ID: "south", Ref: region}}})
	fee.Doc = "revised"
	newVersion := db.Put(fee)
	if old == newVersion || db.Put(db[old]) != old {
		t.Fatal("a ref must commit to the contents")
	}
	next, err := db.Select(shop, "north/policy", newVersion)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ root, where, want string }{
		{shop, "north/policy", old}, {shop, "south", region}, {next, "north/policy", newVersion}, {next, "south", region},
	} {
		got, err := db.At(tc.root, tc.where)
		if err != nil || got != tc.want {
			t.Errorf("at %s got %q %v, want %q", tc.where, got, err, tc.want)
		}
	}
	if _, err := db.Select(shop, "missing", newVersion); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatal("lost position", err)
	}
	fee.ID = "other"
	if _, err := db.Select(shop, "north/policy", db.Put(fee)); err == nil || !strings.Contains(err.Error(), "north/policy") {
		t.Fatal("unapproved replacement", err)
	}
}

func TestRecipeRejectsContainmentCycle(t *testing.T) {
	r := Recipe{Root: "shop", Assets: []Definition{
		{Bubble: Bubble{ID: "shop", Slots: []Slot{{ID: "north", Ref: "area"}}}},
		{Bubble: Bubble{ID: "area", Slots: []Slot{{ID: "back", Ref: "shop"}}}},
	}}
	_, err := r.Resolve(Catalog{})
	if err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "shop") {
		t.Fatal("expected a containment cycle at shop", err)
	}
}

func TestDecodeRejectsAmbiguousDeclarations(t *testing.T) {
	for _, input := range []string{
		`{"root":"shop","root":"other"}`,
		`{"root":"shop","assets":[{"id":"shop","bindings":[{"id":"free"}],"bindings":[]}]}`,
		`{"root":"shop","assets":[{"id":"shop","bindings":[{"want":0,"WANT":500}]}]}`,
		`{"root":"shop","assets":[{"id":"shop","files":{"a":"MQ==","\u0061":"Mg=="}}]}`,
	} {
		var recipe Recipe
		if err := Decode([]byte(input), &recipe); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Errorf("declaration silently replaced in %s: %v", input, err)
		}
	}
	var r Recipe
	if err := Decode([]byte(`{
		"assets":[{"id":"north","bindings":[{"want":0}]},{"id":"south","bindings":[{"want":1}]}],
		"root":"north"
	}`), &r); err != nil {
		t.Fatal(err)
	}
	if err := Decode([]byte("{\"root\":\"s\xff\"}"), &r); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatal("invalid byte changed identity", err)
	}
}
