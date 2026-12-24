package main

import (
	"os"
	"path/filepath"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
	"example.org/bubbleengine/internal/tree"
)

func TestExampleNeedsOnlyTheExecutableAndAnUnusedPath(t *testing.T) {
	cwd := t.TempDir()
	out := filepath.Join(cwd, "two counters")
	if _, err := Run(cwd, []string{"example", out}); err != nil {
		t.Fatal(err)
	}
	db := model.Catalog{}
	root, err := tree.LoadRecipe(filepath.Join(out, "bubble.json"), db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := emit.Render(db, root); err != nil {
		t.Fatal(err)
	}
	next, err := tree.LoadRecipe(filepath.Join(out, "composite.json"), db)
	if err != nil {
		t.Fatal(err)
	}
	trial, err := db.Select(root, "north", next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := emit.Render(db, trial); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(out, "free.json")
	if err := os.WriteFile(extra, []byte("my own rule"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(cwd, []string{"example", out}); err == nil {
		t.Fatal("overwrote existing example")
	}
	if got, err := os.ReadFile(extra); err != nil || string(got) != "my own rule" {
		t.Fatal(err, string(got))
	}
}
