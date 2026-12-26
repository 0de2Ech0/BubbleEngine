package tree

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func TestFrozenInputsIncludeFileSetAndDirtyBytes(t *testing.T) {
	db, root := fixture.NativeMinimal()
	v, err := emit.Render(db, root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := WriteTree(dir, v); err != nil {
		t.Fatal(err)
	}
	editFile(t, dir, "rate/rate.go", []byte("pending"))
	get := func() string {
		digest, err := Freeze(dir, v)
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	first := get()
	editFile(t, dir, "rate/rate.go", []byte("changed twice"))
	second := get()
	editFile(t, dir, "extra.go", []byte("unexpected"))
	third := get()
	editFile(t, dir, ".bubble/private", []byte("metadata"))
	if first == second || second == third || third != get() {
		t.Fatal(first, second, third)
	}
}

func TestLargeCheckoutKeepsExactFingerprintsAndErrorOrder(t *testing.T) {
	dir := t.TempDir()
	view := emit.View{Files: map[string]emit.File{}}
	want := Delta{Untracked: []string{"local.txt"}}
	hashes := map[string]string{}
	for i := range 100 {
		name := fmt.Sprintf("pkg/f%02d", i)
		data := []byte(name)
		view.Files[name] = emit.File{Data: data, Generated: i%5 == 0}
		switch i {
		case 1, 38:
			want.Missing = append(want.Missing, name)
			hashes[name] = ""
			continue
		case 16, 79:
			want.Modified = append(want.Modified, name)
			data = nil // Empty files and missing files have different fingerprints.
		case 35, 90:
			want.Generated = append(want.Generated, name)
			data = []byte("edited")
		}
		editFile(t, dir, name, data)
		hashes[name] = model.Digest(data)
	}
	editFile(t, dir, "local.txt", []byte("private"))
	if got, err := Changes(dir, view); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("changes %+v, want %+v, error %v", got, want, err)
	}
	expected := model.Digest(model.Encode([]any{hashes, want.Untracked}))
	if got, err := Freeze(dir, view); err != nil || got != expected {
		t.Fatalf("fingerprint %s, want %s, error %v", got, expected, err)
	}
	view.Files["pkg/f63?"] = emit.File{}
	view.Files["pkg/f70?"] = emit.File{}
	if _, err := Freeze(dir, view); err == nil || !strings.Contains(err.Error(), "pkg/f63?") {
		t.Fatalf("expected the first unsafe path, got %v", err)
	}
}
