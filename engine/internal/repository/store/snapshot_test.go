package store

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestSnapshotIsOnlyTheReachableClosure(t *testing.T) {
	db, root := fixture.NativeMinimal()
	unused := db.Put(model.Bubble{ID: "private", Doc: "not for this release"})
	arc, err := SnapshotOf(db, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(arc.Objects) != 3 || arc.Objects[unused].ID != "" {
		t.Fatalf("unexpected closure %d", len(arc.Objects))
	}
	copy, err := DecodeSnapshot(model.Encode(arc))
	if err != nil {
		t.Fatal(err)
	}
	a, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := emit.Render(copy.Objects, copy.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(model.Encode(a.Files), model.Encode(b.Files)) {
		t.Fatal("files do not reproduce")
	}
	arc.Objects[unused] = db[unused]
	if _, err := DecodeSnapshot(model.Encode(arc)); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatal("hidden baggage", err)
	}
	delete(arc.Objects, unused)
	delete(arc.Objects, arc.Objects[root].Slots[0].Ref)
	if _, err := DecodeSnapshot(model.Encode(arc)); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatal("dangling pin", err)
	}
}

func TestSnapshotNeverReplacesAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "held")
	if err := os.WriteFile(name, []byte("mine"), 0644); err != nil {
		t.Fatal(err)
	}
	r := proofRepo(t)
	if _, err := r.SaveSnapshot(name, r.State.Root); !os.IsExist(err) {
		t.Fatal("occupied path should be rejected")
	}
	if data, _ := os.ReadFile(name); string(data) != "mine" {
		t.Fatal("lost user file")
	}
}
