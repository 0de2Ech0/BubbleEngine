package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNeverReadsThroughLinks(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	target := filepath.Join(other, "value")
	if err := os.WriteFile(target, []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"link": target, "dir": other} {
		if err := os.Symlink(path, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	f := fixtureFile("ok", ".", false)
	s, err := compareCheckout(root, map[string]file{"link": f, "dir/value": f})
	if err != nil || s.Matched != 0 || len(s.Drift) != 2 || s.Special != 1 {
		t.Fatal(s, err)
	}
	if _, err := compareCheckout(filepath.Join(root, "dir"), map[string]file{"value": f}); err == nil {
		t.Fatal("root link was followed")
	}
}
