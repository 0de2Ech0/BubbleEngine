package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
)

func TestPublishDoesNotMoveTheProject(t *testing.T) {
	db, root := fixture.NativeMinimal()
	dir := t.TempDir()
	r := NewRepo(dir)
	r.DB = db
	v, err := emit.Render(r.DB, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit("init", root, root, emit.View{}, v); err != nil {
		t.Fatal(err)
	}
	child := v.Root.Children["north"].Bubble
	child.Doc = "revised"
	newRef := db.Put(child)
	if err := r.Commit("publish", root, newRef, v, v); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.State.Root != root || reopened.State.Published[newRef] == "" {
		t.Fatalf("unexpected root or lost publication %v", reopened.State)
	}
	if _, err := reopened.Load(newRef); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Load("shipping@unknown"); err == nil {
		t.Fatal("unpublished ref")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "north", "fee.go")); err != nil || string(data) != string(child.Files["fee.go"]) {
		t.Fatal("managed file mismatch", err)
	}
}

func TestStaleWriterCannotChangeRoot(t *testing.T) {
	dir := t.TempDir()
	db, root := fixture.NativeMinimal()
	v, _ := emit.Render(db, root)
	a, b := NewRepo(dir), NewRepo(dir)
	a.DB, b.DB = db, db
	if err := a.Commit("init", root, root, emit.View{}, v); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit("init", root, root, emit.View{}, v); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatal("stale state must be rejected", err)
	}
}

func TestUnchangedReadDoesNotModifyState(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenRepo(dir); err == nil || !strings.Contains(err.Error(), "metadata") {
		t.Fatal("missing metadata", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".bubble")); !os.IsNotExist(err) {
		t.Fatal("read created a database")
	}
}
