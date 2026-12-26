package store

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/policy"
	"example.org/bubbleengine/internal/repository/provenance"
)

func TestMetadataReplacement(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("a", 128), strings.Repeat("包", 46), strings.Repeat("b", 112))
	name := filepath.Join(dir, "state.json")
	for _, next := range []string{"old", "confirmed"} {
		if err := atomicWrite(name, []byte(next)); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(raw); got != next {
			t.Fatalf("metadata replacement: got %q, want %q", got, next)
		}
	}
}

func TestOwnerChecksAreSharedByRepairAndTransfer(t *testing.T) {
	r := proofRepo(t)
	r.State.Pending = &Intent{}
	for _, want := range []string{"be recover", "current owner"} {
		if err := r.checkOwner(); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "transfer") {
			t.Fatalf("want operation-independent %s diagnostic, got %v", want, err)
		}
		r.State.Pending = nil
		r.State.Team = &policy.Team{Owner: "another"}
	}
}

func TestReadConsistentUsesCommittedState(t *testing.T) {
	r := proofRepo(t)
	original := model.Encode(r.State)
	if err := r.ReadConsistent(func(v Reading) error {
		if !bytes.Equal(original, model.Encode(v.State)) {
			t.Fatal("not the selected state")
		}
		delete(v.State.Published, v.State.Root)
		v.State.History[0].Action = "changed"
		if release, err := LockWriter(r.meta("writer")); err == nil {
			release()
			t.Fatal("reader did not hold the writer lock")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, model.Encode(r.State)) {
		t.Fatal("read result aliases live state")
	}
	r.State.History[0].Action = "open"
	if err := r.ReadConsistent(func(Reading) error { t.Fatal("uncommitted history disclosed"); return nil }); err == nil {
		t.Fatal("allowed an in-memory change")
	}
}

func TestDeliveryCannotReplaceExistingState(t *testing.T) {
	r := proofRepo(t)
	if err := r.InitCopy(r.State, r.DB); err == nil {
		t.Fatal("replaced existing database")
	}
	before := model.Encode(r.State)
	replay, err := r.CommitDelivery(func(Reading) (*Addition, error) { return nil, nil })
	if err != nil || replay != "" {
		t.Fatal("replay advanced the index", replay, err)
	}
	id, err := r.CommitDelivery(func(v Reading) (*Addition, error) {
		delete(v.State.Published, v.State.Root)
		d := provenance.Delivery{Added: []string{v.State.Root}}
		return &Addition{Catalog: r.DB, Receipt: d, Recheck: func() error { return nil }}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "already published") || id != "" {
		t.Fatal(id, err)
	}
	again, err := OpenRepo(r.Dir)
	if err != nil || !bytes.Equal(before, model.Encode(again.State)) || !bytes.Equal(before, model.Encode(r.State)) {
		t.Fatal("changed state", err)
	}
}
