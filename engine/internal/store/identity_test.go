package store

import (
	"os"
	"path/filepath"
	"testing"

	"example.org/bubbleengine/internal/policy"
)

func TestIdentitiesStayOutsideTheTree(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := NewRepo(".").Issue("alice", "alice.json"); err == nil {
		t.Fatal("relative working directory accepted an internal profile")
	}
	r := proofRepo(t)
	if _, err := r.Issue("alice", filepath.Join(r.Dir, "alice.json")); err == nil {
		t.Fatal("key in checkout")
	}
	path := filepath.Join(t.TempDir(), "alice.json")
	digest, err := r.Issue("alice", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Issue("bob", path); err == nil {
		t.Fatal("overwrote profile")
	}
	r.State.Team = &policy.Team{Owner: "alice", Members: map[string]policy.Grant{"alice": {Digest: digest, Task: "admin", Scope: ".", Revision: "v1"}}}
	if err := r.Identify(path); err != nil || r.Actor != "alice" || r.Authority == "" {
		t.Fatal(r.Actor, err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.finalCheck(r.State); err == nil {
		t.Fatal("identity changed while running")
	}
}

func TestApplyMustMatchTheRecordedReview(t *testing.T) {
	r := proofRepo(t)
	r.Actor = "bob"
	r.State.Team = &policy.Team{Owner: "bob", Members: map[string]policy.Grant{
		"alice": {Task: "tax", Scope: "north", Revision: "a"},
		"bob":   {Task: "qa", Scope: ".", Revision: "b", Review: true},
	}}
	a := policy.Assignment{Actor: "alice", Task: "tax", Slot: "north", Revision: "a"}
	details := Review{Revision: "b", Target: r.State.Root, Environment: "sdk", Report: "report"}
	ref, _ := r.DB.At(r.State.Root, "north")
	event := Event{Action: "apply", Item: "stage-id", Approval: "unchecked", Assignment: &a, Root: r.State.Root, Ref: ref, Details: &details, Selections: map[string]string{"north": ref}}
	if err := r.authorize(event); err == nil {
		t.Fatal("unrecorded approval accepted")
	}
	r.State.History = append(r.State.History, Event{Op: "approved", Action: "review", Item: event.Item, Assignment: &a, By: "bob", Root: r.State.Root, Details: &details})
	event.Approval = "approved"
	if err := r.authorize(event); err != nil {
		t.Fatal(err)
	}
	event.Root = "some-other-root"
	if err := r.authorize(event); err == nil {
		t.Fatal("swapped approval target")
	}
}

func TestReviewCanPublishOnlyTheExactSubmission(t *testing.T) {
	r := proofRepo(t)
	r.Actor = "bob"
	r.State.Team = &policy.Team{Owner: "bob", Members: map[string]policy.Grant{
		"alice": {Task: "rates", Scope: "north", Revision: "a"},
		"bob":   {Task: "qa", Scope: ".", Revision: "b", Review: true},
	}}
	a := policy.Assignment{Actor: "alice", Task: "rates", Slot: "north", Revision: "a"}
	before := r.State.Root
	old, err := r.DB.At(before, a.Slot)
	if err != nil {
		t.Fatal(err)
	}
	asset := r.DB[old]
	asset.Doc = "reviewed"
	draft, err := r.SaveNote(Submission{Draft: "one", Asset: asset})
	if err != nil {
		t.Fatal(err)
	}
	r.State.History = append(r.State.History, Event{Action: "stage", Item: draft, Assignment: &a, Root: before, Ref: old})
	target, err := r.DB.Select(before, a.Slot, r.DB.Put(asset))
	if err != nil {
		t.Fatal(err)
	}
	review := Review{Target: target, Revision: "b"}
	event := Event{Action: "review", Item: draft, Assignment: &a, Root: before, Ref: target, Details: &review}
	if err := r.authorize(event); err == nil {
		t.Fatal("implicit publication")
	}
	review.Publish = true
	if err := r.authorize(event); err != nil {
		t.Fatal(err)
	}
	event.Root = target
	if err := r.authorize(event); err == nil {
		t.Fatal("review changed a pin")
	}
	event.Root = before
	asset.Doc = "different"
	unchecked, err := r.DB.Select(before, a.Slot, r.DB.Put(asset))
	if err != nil {
		t.Fatal(err)
	}
	event.Ref = unchecked
	review.Target = unchecked
	if err := r.authorize(event); err == nil {
		t.Fatal("reviewed different bytes")
	}
}
