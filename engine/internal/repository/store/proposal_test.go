package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

// The same journal protects a selection, source and requirement together.
// Stop while holding the real lock, including a partially materialized view.
func TestCompoundProcessDeath(t *testing.T) {
	const key = "BUBBLE_TEST_BATCH_PHASE"
	const path = "BUBBLE_TEST_BATCH_EMPTY_ROOT"
	db, base := fixture.NativeMinimal()
	current, err := emit.Render(db, base)
	if err != nil {
		t.Fatal(err)
	}
	rate := current.Root.Children["rate"].Ref
	north := current.Root.Children["north"].Ref
	notes := []byte("new instructions\n")
	p := model.Proposal{Version: 1, Base: base, Authority: "local", Scope: ".", Edits: []model.Edit{
		{At: ".", From: base, Slot: &model.Delta[model.Slot]{After: &model.Slot{ID: "low", Ref: rate}}},
		{At: ".", From: base, Binding: &model.Delta[model.Binding]{After: &model.Binding{ID: "added", Target: "low.Charge", Timing: "test", Check: "equal/1", Input: 3, Want: 3}}},
		{At: "north", From: north, File: &model.FileEdit{Name: "notes.md", Hash: "-", Data: &notes}},
	}}
	if phase := os.Getenv(key); phase != "" {
		dir := os.Getenv(path)
		if items, err := os.ReadDir(dir); err != nil || len(items) != 0 {
			t.Fatal("empty test workspace required")
		}
		r := NewRepo(dir)
		r.DB = db
		if err := r.Commit("open", base, base, emit.View{}, current); err != nil {
			t.Fatal(err)
		}
		p.Head = r.State.Head()
		root, pins, err := r.Rebuild(p, "")
		if err != nil {
			t.Fatal(err)
		}
		next, err := emit.Render(db, root)
		if err != nil {
			t.Fatal(err)
		}
		r.Observe = func(step string) error {
			if step == phase {
				os.Exit(29)
			}
			return nil
		}
		t.Fatal("missed crash", r.Apply(Event{Action: "change", Root: root, Ref: root, Selections: pins}, current, next))
	}
	target, pins, err := db.Compose(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"prepared", "visible", "file", "written"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestCompoundProcessDeath$")
			cmd.Env = append(os.Environ(), key+"="+phase, path+"="+dir)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 29 {
				t.Fatalf("%v %s", err, out)
			}
			want, count := target, 2
			if phase == "prepared" {
				want, count = base, 1
			}
			if phase == "visible" {
				name := filepath.Join(dir, "north", "notes.md")
				if err := os.WriteFile(name, []byte("later work"), 0644); err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 2; i++ {
					if _, err := Recover(dir); err == nil || !strings.Contains(err.Error(), "notes.md") {
						t.Fatal(err)
					}
					if got, err := os.ReadFile(name); err != nil || string(got) != "later work" {
						t.Fatal("overwrote new edit", err)
					}
				}
				if err := os.Rename(name, filepath.Join(t.TempDir(), "saved")); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 2; i++ {
				if _, err := Recover(dir); err != nil {
					t.Fatal(err)
				}
				r, err := OpenRepo(dir)
				if err != nil {
					t.Fatal(err)
				}
				if r.State.Root != want || len(r.State.History) != count {
					t.Fatal("incomplete or duplicate selection")
				}
				for _, ref := range pins {
					if r.State.Released(ref) != (count == 2) {
						t.Fatal("partial publication", ref)
					}
				}
				v, err := emit.Render(db, want)
				if err != nil {
					t.Fatal(err)
				}
				changes, err := tree.Changes(dir, v)
				if err != nil || len(changes.Untracked)+len(changes.Modified)+len(changes.Generated)+len(changes.Missing) != 0 {
					t.Fatal(changes, err)
				}
			}
		})
	}
}
