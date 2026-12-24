package tree

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"testing"
)

func TestFrozenInputsIncludeFileSetAndDirtyBytes(t *testing.T) {
	db, root := fixture.NativeShop()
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
