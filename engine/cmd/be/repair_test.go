package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

func TestRepairDocsOnlyCreatesConfirmedFiles(t *testing.T) {
	r, v := shopRepo(t)
	entry := filepath.Join(r.Dir, "north", "north_doc.md")
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if _, err := tree.ReadDraft(r.Dir, v, "north"); err == nil || !strings.Contains(err.Error(), "missing managed file") {
		t.Fatal("draft silently skipped missing document", err)
	}
	preview := func() string {
		t.Helper()
		out, err := Run(r.Dir, []string{"repair-docs", "--preview"})
		if err != nil {
			t.Fatal(err)
		}
		d := out.(result)
		digest := d["digest"].(string)
		if len(digest) != 64 || d["root"] != r.State.Root || !strings.Contains(string(model.Encode(d["generated"])), "north/north_doc.md") {
			t.Fatalf("wrong repair plan: %v", d)
		}
		return digest
	}
	confirm := func(sum string) error {
		t.Helper()
		_, err := Run(r.Dir, []string{"repair-docs", "--expect", sum})
		return err
	}
	first := preview()
	draft := filepath.Join(r.Dir, "north", "fee.go")
	extra := filepath.Join(r.Dir, "notes.txt")
	for _, file := range []string{draft, extra} {
		if err := os.WriteFile(file, []byte("private draft"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := confirm(first); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("accepted stale plan", err)
	}
	if _, err := os.Lstat(entry); !os.IsNotExist(err) {
		t.Fatal("preview or refusal wrote a file", err)
	}
	second := preview()
	if err := confirm(second); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(entry)
	if err != nil || !bytes.Equal(got, v.Files["north/north_doc.md"].Data) {
		t.Fatal("incorrect generated document", err)
	}
	for _, file := range []string{draft, extra} {
		if got, err := os.ReadFile(file); err != nil || string(got) != "private draft" {
			t.Fatal("overwrote local edit", file, err)
		}
	}
	after, err := store.OpenRepo(r.Dir)
	if err != nil || !bytes.Equal(model.Encode(r.State), model.Encode(after.State)) {
		t.Fatal("changed project metadata", err)
	}
	if err := confirm(second); err == nil {
		t.Fatal("replayed stale confirmation")
	}
	digest := ""
	for _, args := range [][]string{{"--preview"}, {"--expect", ""}} {
		if len(args) == 2 {
			args[1] = digest
		}
		out, err := repairDocs(after, args)
		if err != nil {
			t.Fatal(err)
		}
		plan := out.(result)
		if string(model.Encode(plan["generated"])) != "{}" || digest != "" && plan["digest"] != digest || plan["root"] != r.State.Root {
			t.Fatalf("unexpected empty repair: %v", plan)
		}
		digest = plan["digest"].(string)
	}
}

func TestRepairDocsProtectsExistingFiles(t *testing.T) {
	for _, file := range []string{"rate/rate_doc.md", "north/zz_bubble.go", "north/fee.go"} {
		t.Run(file, func(t *testing.T) {
			r, _ := shopRepo(t)
			missing := filepath.Join(r.Dir, "shop_doc.md")
			if err := os.Remove(missing); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(r.Dir, file)
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(file, ".md") {
				if err := os.WriteFile(target, []byte("my document"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Run(r.Dir, []string{"repair-docs", "--preview"}); err == nil || !strings.Contains(err.Error(), file) {
				t.Fatalf("unrecognised worktree: %v", err)
			}
			if _, err := os.Lstat(missing); !os.IsNotExist(err) {
				t.Fatal("changed files on conflict", err)
			}
		})
	}
}

func TestRepairDocsRequiresOwner(t *testing.T) {
	dir, owner, writer := managedProject(t)
	if err := os.Remove(filepath.Join(dir, "shop_doc.md")); err != nil {
		t.Fatal(err)
	}
	args := []string{"repair-docs", "--preview"}
	t.Setenv("BE_IDENTITY", owner)
	out, err := Run(dir, args)
	if err != nil {
		t.Fatal(err)
	}
	confirm := []string{"repair-docs", "--expect", out.(result)["digest"].(string)}
	t.Setenv("BE_IDENTITY", writer)
	for _, a := range [][]string{args, confirm} {
		if _, err := Run(dir, a); err == nil || !strings.Contains(err.Error(), "owner") {
			t.Fatal("writer could repair checkout", err)
		}
	}
	t.Setenv("BE_IDENTITY", owner)
	if _, err := Run(dir, confirm); err != nil {
		t.Fatal(err)
	}
}

func TestRepairDocsKeepsLateEdit(t *testing.T) {
	r, _ := shopRepo(t)
	name := filepath.Join(r.Dir, "shop_doc.md")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	plan, err := repairDocs(r, []string{"--preview"})
	if err != nil {
		t.Fatal(err)
	}
	r.Guard = func() error { return os.WriteFile(name, []byte("mine"), 0600) }
	if _, err := repairDocs(r, []string{"--expect", plan.(result)["digest"].(string)}); err == nil {
		t.Fatal("claimed success over a late edit")
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "mine" {
		t.Fatal("late edit lost", err)
	}
}

func TestRepairDocsRefusesLeftoversInEmbeddedDirectory(t *testing.T) {
	db := model.Catalog{}
	root := db.Put(model.Bubble{ID: "catalog", Go: "main", Files: map[string][]byte{
		"go.mod":    []byte("module example.org/test\n"),
		"main.go":   []byte("package main\nimport _ \"embed\"\n//go:embed *.md\nvar title string\nfunc main(){}\n"),
		"README.md": []byte("catalog"),
	}})
	r, v := initShop(t, db, root)
	doc := "be_docs/root.catalog_doc.md"
	name := filepath.Join(r.Dir, doc)
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(name, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(r.Dir, []string{"repair-docs", "--preview"}); err == nil || !strings.Contains(err.Error(), "root.catalog_doc.md") {
		t.Fatal("expected target directory collision", err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	prior := filepath.Join(r.Dir, "catalog_doc.md")
	if err := os.WriteFile(prior, v.Files[doc].Data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(r.Dir, []string{"repair-docs", "--preview"}); err == nil || !strings.Contains(err.Error(), "catalog_doc.md") {
		t.Fatal("unreviewed legacy document would stay embedded", err)
	}
	if data, err := os.ReadFile(prior); err != nil || !bytes.Equal(data, v.Files[doc].Data) {
		t.Fatal("edited the untracked file", err)
	}
}
