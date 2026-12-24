package tree

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/model"
)

func TestReadOnlyOnePosition(t *testing.T) {
	db, root := fixture.NativeShop()
	view, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, f := range view.Files {
		editFile(t, dir, name, f.Data)
	}
	editFile(t, dir, "rate/rate.go", []byte("unfinished"))
	f := view.Files["north/fee.go"]
	source := append(append([]byte{}, f.Data...), []byte("// policy change\n")...)
	editFile(t, dir, "north/fee.go", source)
	draft, err := ReadDraft(dir, view, "north")
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Changed) != 1 || draft.Changed[0] != "north/fee.go" || !bytes.Equal(draft.Asset.Files["fee.go"], source) || draft.Ref == view.Root.Children["north"].Ref {
		t.Fatalf("wrong edit %v %s", draft.Changed, draft.Ref)
	}
	if model.Reference(view.Root.Children["north"].Bubble) != view.Root.Children["north"].Ref {
		t.Fatal("mutated baseline")
	}
	editFile(t, dir, "north/zz_bubble.go", []byte("manual change"))
	if _, err := ReadDraft(dir, view, "north"); err == nil || !strings.Contains(err.Error(), "generated") {
		t.Fatalf("missing generated conflict %v", err)
	}
}

func TestFirstExpansionNeverOverwritesUntrackedFile(t *testing.T) {
	db, root := fixture.NativeShop()
	view, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	editFile(t, dir, "rate/rate.go", []byte("mine"))
	_, err = PlanFiles(dir, emit.View{}, view)
	if err == nil || !strings.Contains(err.Error(), "rate/rate.go") {
		t.Fatalf("wanted conflict at rate/rate.go, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
		t.Fatal("preview wrote before conflict")
	}
}

func TestUnsafeFileNames(t *testing.T) {
	for _, s := range []string{"..", "x/../y", "/etc", "C:/x", "x\\y", "file.:stream", "nUl.json", "a/COM3", ".bubble/project.json", "a/.git/x"} {
		if model.SafeName(s) {
			t.Errorf("unsafe: %q", s)
		}
	}
}

func TestStrictRecipeAndCorruptSnapshot(t *testing.T) {
	dir := t.TempDir()
	editFile(t, dir, "bad.json", []byte(`{"root":"empty","assets":[{"id":"empty","requiredTest":true}]}`))
	if _, err := LoadRecipe(filepath.Join(dir, "bad.json"), model.Catalog{}); err == nil || !strings.Contains(err.Error(), "requiredTest") {
		t.Fatal("unknown requirement", err)
	}
	db, root := fixture.NativeShop()
	doc := db[root]
	doc.Doc += "tamper"
	db[root] = doc
	if _, err := emit.Render(db, root); err == nil || !strings.Contains(err.Error(), "invalid object") {
		t.Fatal("tamper", err)
	}
}
func editFile(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestPortableTransitions(t *testing.T) {
	old := emit.View{Files: map[string]emit.File{"rates.txt": {Data: []byte("keep")}}}
	for _, name := range []string{"RATES.txt", "RATES.txt/fee", "rates.txt/new"} {
		dir := t.TempDir()
		next := emit.View{Files: map[string]emit.File{name: {Data: []byte("keep")}}}
		if _, err := PlanFiles(dir, old, next); err == nil || !strings.Contains(err.Error(), "rates.txt") {
			t.Errorf("ambiguous transition to %s could never finish on all hosts: %v", name, err)
		}
	}
	for _, name := range []string{"company.txt", "com12.txt", "lpt23.txt", "comlpt1.txt"} {
		if !model.SafeName(name) {
			t.Errorf("regular file %s incorrectly reserved", name)
		}
	}
}
