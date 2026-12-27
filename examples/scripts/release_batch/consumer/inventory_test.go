package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The consumer owns both sets before it admits either implementation.
// Only the gate's content reference in the generated documentation varies.
func TestEntryInventory(t *testing.T) {
	data, err := os.ReadFile("approved.json")
	if err != nil {
		t.Fatal(err)
	}
	var sets map[string]map[string]string
	if err = json.Unmarshal(data, &sets); err != nil {
		t.Fatal(err)
	}
	var root string
	for _, dir := range []string{"gate", "internal/cohort/gate"} {
		p := filepath.Join("..", "..", dir)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			if root != "" {
				t.Fatal("two locations")
			}
			root = p
		}
	}
	if root == "" {
		t.Fatal("gate missing")
	}
	expected := sets["go"]
	if _, err := os.Stat(filepath.Join(root, "assets")); err == nil {
		expected = sets["worker"]
	}
	doc := regexp.MustCompile("gate@[0-9a-f]{64}")
	err = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("unexpected file %s", p)
		}
		name, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if name == "gate_doc.md" {
			if len(doc.FindAll(src, -1)) != 1 {
				return fmt.Errorf("unreviewed reference")
			}
			src = doc.ReplaceAll(src, []byte("gate@REF"))
		}
		if fmt.Sprintf("%x", sha256.Sum256(src)) != expected[name] {
			return fmt.Errorf("unreviewed %s", name)
		}
		delete(expected, name)
		return nil
	})
	if err != nil || len(expected) > 0 {
		t.Fatal("gate inventory", err, "missing", expected)
	}
}
