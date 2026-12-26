package store

import (
	"errors"
	"os"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/tree"
)

func proofRepo(t *testing.T) *Repo {
	t.Helper()
	r := NewRepo(t.TempDir())
	db, root := fixture.NativeMinimal()
	r.DB = db
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	// These tests start after checkout. Commit still verifies the files
	// and creates a fresh history for each repository.
	if err := tree.WriteTree(r.Dir, v); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit("init", root, root, emit.View{}, v); err != nil {
		t.Fatal(err)
	}
	return r
}

func reservePrice(t *testing.T, r *Repo, want string) {
	t.Helper()
	err := r.Reserve(func(held map[string][]byte) []string {
		if string(held["price"]) != want {
			t.Fatalf("price evidence %q, want %q", held["price"], want)
		}
		return []string{"price"}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLatestVerificationOwnsTheResult(t *testing.T) {
	a := proofRepo(t)
	reservePrice(t, a, "")
	a.Proofs = map[string][]byte{"price": []byte("initial")}
	if err := a.Complete(); err != nil {
		t.Fatal(err)
	}
	b, err := OpenRepo(a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	reservePrice(t, a, "initial")
	reservePrice(t, b, "") // later verifier rejects, never completes
	a.Proofs = map[string][]byte{"price": []byte("late success")}
	if err := a.Complete(); err == nil || !strings.Contains(err.Error(), "superseded") {
		t.Fatal(err)
	}
	reservePrice(t, a, "")
	a.Guard = func() error { return errors.New("changed during verification") }
	if err := a.Complete(); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	reservePrice(t, b, "")
	b.Proofs = map[string][]byte{"price": []byte("verified")}
	if err := b.Complete(); err != nil {
		t.Fatal(err)
	}
	reservePrice(t, b, "verified")
}

func TestDamagedEvidenceOnlyCostsAnotherRun(t *testing.T) {
	r := proofRepo(t)
	reservePrice(t, r, "")
	r.Proofs = map[string][]byte{"price": []byte("held")}
	if err := r.Complete(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.meta("evidence.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	reservePrice(t, r, "")
	if _, err := OpenRepo(r.Dir); err != nil {
		t.Fatal(err)
	}
}

func TestDamagedFixedInputCannotBePromoted(t *testing.T) {
	r := proofRepo(t)
	reservePrice(t, r, "")
	current, err := r.DB.At(r.State.Root, "rate")
	if err != nil {
		t.Fatal(err)
	}
	path, err := r.object(current)
	if err != nil {
		t.Fatal(err)
	}
	r.Proofs = map[string][]byte{"price": []byte("late fresh result")}
	if err := os.WriteFile(path, []byte("changed externally"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.Complete(); err == nil || !strings.Contains(err.Error(), "fixed input") {
		t.Fatal(err)
	}
}

func TestReuseDoesNotWriteOrOverruleInvalidation(t *testing.T) {
	a := proofRepo(t)
	reservePrice(t, a, "")
	a.Proofs = map[string][]byte{"price": []byte("good")}
	if err := a.Complete(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(a.meta("evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	read := func() {
		t.Helper()
		err := a.Reserve(func(held map[string][]byte) []string {
			if string(held["price"]) != "good" {
				t.Fatal("lost price")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		a.Proofs = map[string][]byte{}
	}
	read()
	if err := a.Complete(); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(a.meta("evidence.json"))
	if err != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
		t.Error("read-only check replaced evidence", err)
	}
	read()
	b, err := OpenRepo(a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	reservePrice(t, b, "good")
	if err := a.Complete(); err == nil || !strings.Contains(err.Error(), "superseded") {
		t.Fatal("read used retired proof", err)
	}
}
