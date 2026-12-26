package model

import (
	"strings"
	"testing"
)

func TestOneCompoundCandidateAndNoAuthorityFromLabels(t *testing.T) {
	db := Catalog{}
	old := db.Put(Bubble{ID: "fee", Go: "fee", Files: map[string][]byte{"x.go": []byte("v1")}})
	next := db.Put(Bubble{ID: "fee", Go: "fee", Files: map[string][]byte{"x.go": []byte("v2")}})
	root := db.Put(Bubble{ID: "shop", Slots: []Slot{{ID: "north", Ref: old}, {ID: "south", Ref: old}}})
	data := []byte("v3")
	p := Proposal{Version: 1, Base: root, Scope: ".", Edits: []Edit{
		{At: ".", From: root, Slot: &Delta[Slot]{After: &Slot{ID: "west", Ref: old}}},
		{At: "north", From: old, Select: next},
		{At: "south", From: old, File: &FileEdit{Name: "x.go", Hash: Digest([]byte("v1")), Data: &data}},
		{At: ".", From: root, Binding: &Delta[Binding]{After: &Binding{ID: "promised", Target: "west.X", Timing: "test", Group: "managed"}}},
	}}
	test, refs, err := db.Compose(p)
	if err != nil || len(refs) != 3 || refs["."] != test || refs["north"] != next || string(db[refs["south"]].Files["x.go"]) != "v3" || len(db[test].Slots) != 3 || len(db[test].Bindings) != 1 {
		t.Fatal(test, refs, err)
	}
	if Reference(db[root]) != root || Reference(db[old]) != old {
		t.Fatal("base modified")
	}
	for _, tc := range []struct {
		why    string
		mutate func(*Proposal)
	}{
		{"scope", func(q *Proposal) { q.Scope = "north" }},
		{"duplicate", func(q *Proposal) { q.Edits = append(q.Edits, q.Edits[0]) }},
		{"previous", func(q *Proposal) { q.Edits[0].From = next }},
		{"previous", func(q *Proposal) { q.Edits[2].File.Hash = "unexpected" }},
		{"overlap", func(q *Proposal) { q.Edits[0].Slot = &Delta[Slot]{Before: &Slot{ID: "north", Ref: old}} }},
		{"previous", func(q *Proposal) {
			q.Edits[3].Binding.Before = q.Edits[3].Binding.After
			q.Edits[3].Binding.After = nil
		}},
		{"empty", func(q *Proposal) { q.Edits = nil }},
	} {
		var q Proposal
		if err := Decode(Encode(p), &q); err != nil {
			t.Fatal(err)
		}
		tc.mutate(&q)
		if _, _, err := db.Compose(q); err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Error(tc.why, err)
		}
	}
}
